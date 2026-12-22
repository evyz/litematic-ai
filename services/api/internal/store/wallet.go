package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrFunds = errors.New("Not enough tokens")
var ErrAmount = errors.New("payment amount differs")

type Wallet struct {
	Name         string  `json:"name"`
	Spent        int64   `json:"spent"`
	Added        int64   `json:"added"`
	HasMore      bool    `json:"hasMore" gorm:"-"`
	Balance      int64   `json:"balance"`
	Reserved     int64   `json:"reserved"`
	Entries      []Entry `json:"entries" gorm:"-"`
	TopUpEnabled bool    `json:"topUpEnabled" gorm:"-"`
}
type Entry struct {
	ID           int64     `json:"id,string"`
	Prompt       string    `json:"prompt,omitempty"`
	Project      string    `json:"project,omitempty"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	Kind         string    `json:"kind"`
	Tokens       int64     `json:"tokens"`
	BalanceAfter int64     `json:"balanceAfter"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (s *Store) Wallet(ctx context.Context, id int64) (Wallet, error) {
	return s.WalletPage(ctx, id, 0, "")
}

// Kinds of history: everything, only credits (top-ups and welcome tokens) or only spending.
const (
	HistoryAll      = ""
	HistoryCredits  = "credits"
	HistorySpending = "spending"
)

func (s *Store) WalletPage(ctx context.Context, id, before int64, history string) (Wallet, error) {
	var w Wallet
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("users").Select("name,balance,reserved").Clauses(clause.Locking{Strength: "SHARE"}).Where("id=?", id).Take(&w).Error; err != nil {
			return err
		}
		var totals struct{ Spent, Added int64 }
		if err := tx.Raw(`select coalesce(-sum(tokens) filter(where kind='generation'),0) spent,
coalesce(sum(tokens) filter(where kind<>'generation'),0) added from wallet_entries where user_id=?`, id).Scan(&totals).Error; err != nil {
			return err
		}
		w.Spent, w.Added = totals.Spent, totals.Added
		q := tx.Table("wallet_entries e").Select(`e.id,e.kind,e.tokens,e.balance_after,e.created_at,
g.prompt,g.input_tokens,g.output_tokens,m.name as project`).
			Joins("left join generations g on g.id=e.generation_id").
			Joins("left join chats c on c.id=g.chat_id").
			Joins("left join maps m on m.id=c.map_id").
			Where("e.user_id=?", id)
		if before > 0 {
			q = q.Where("e.id < ?", before)
		}
		switch history {
		case HistoryCredits:
			q = q.Where("e.kind <> 'generation'")
		case HistorySpending:
			q = q.Where("e.kind = 'generation'")
		}
		w.Entries = []Entry{}
		if err := q.Order("e.id desc").Limit(51).Scan(&w.Entries).Error; err != nil {
			return err
		}
		if len(w.Entries) > 50 {
			w.HasMore = true
			w.Entries = w.Entries[:50]
		}
		return nil
	})
	return w, err
}

type DailySpend struct {
	Day    string `json:"day"`
	Tokens int64  `json:"tokens"`
}

// Aggregate the complete ledger independently of transaction history pagination.
func (s *Store) DailySpending(ctx context.Context, id int64, zone string) ([]DailySpend, error) {
	days := []DailySpend{}
	err := s.db.WithContext(ctx).Raw(`
select to_char(created_at at time zone ?, 'YYYY-MM-DD') as day, -sum(tokens) as tokens
from wallet_entries where user_id=? and kind='generation' and tokens<0
and created_at >= (((now() at time zone ?)::date - 364)::timestamp at time zone ?)
group by 1 order by 1`, zone, id, zone, zone).Scan(&days).Error
	return days, err
}

func (s *Store) walletTx(ctx context.Context, id int64, fn func(*gorm.DB, Wallet) (bool, error)) error {
	var changed bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var w Wallet
		if err := tx.Table("users").Select("balance,reserved").Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Where("id=?", id).Take(&w).Error; err != nil {
			return err
		}
		var err error
		changed, err = fn(tx, w)
		return err
	})
	if err == nil && changed && s.OnWallet != nil {
		s.OnWallet(id)
	}
	return err
}

func (s *Store) CreatePayment(ctx context.Context, id int64) (string, error) {
	var payment string
	err := s.db.WithContext(ctx).Raw("insert into payments(user_id) values (?) returning id", id).Scan(&payment).Error
	return payment, err
}

func (s *Store) Pay(ctx context.Context, payment string, tokens int64) error {
	var id int64
	res := s.db.WithContext(ctx).Raw("select user_id from payments where id=?", payment).Scan(&id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return s.walletTx(ctx, id, func(tx *gorm.DB, w Wallet) (bool, error) {
		res := tx.Exec("update payments set status='paid',tokens=?,paid_at=now() where id=? and status='pending'", tokens, payment)
		if res.Error != nil {
			return false, res.Error
		}
		if res.RowsAffected == 0 {
			var amount int64
			if err := tx.Raw("select tokens from payments where id=?", payment).Scan(&amount).Error; err != nil {
				return false, err
			}
			if amount != tokens {
				return false, ErrAmount
			}
			return false, nil
		}
		if err := tx.Exec("update users set balance=balance+? where id=?", tokens, id).Error; err != nil {
			return false, err
		}
		return true, tx.Exec("insert into wallet_entries(user_id,kind,tokens,balance_after,payment_id) values (?,'topup',?,?,?)", id, tokens, w.Balance+tokens, payment).Error
	})
}

// GrantWelcome gives the account its welcome tokens once. Nothing happens if it already has them.
func (s *Store) GrantWelcome(ctx context.Context, id, tokens int64) error {
	if tokens <= 0 {
		return nil
	}
	return s.walletTx(ctx, id, func(tx *gorm.DB, w Wallet) (bool, error) {
		res := tx.Exec(`insert into wallet_entries(user_id,kind,tokens,balance_after) values (?,'welcome',?,?)
on conflict (user_id) where kind='welcome' do nothing`, id, tokens, w.Balance+tokens)
		if res.Error != nil || res.RowsAffected == 0 {
			return false, res.Error
		}
		return true, tx.Exec("update users set balance=balance+? where id=?", tokens, id).Error
	})
}

// Credits returns the credits the user has not seen in the notifications yet, newest first.
func (s *Store) Credits(ctx context.Context, id int64) ([]Entry, error) {
	entries := []Entry{}
	err := s.db.WithContext(ctx).Table("wallet_entries e").Select("e.id,e.kind,e.tokens,e.balance_after,e.created_at").
		Joins("join users u on u.id=e.user_id").
		Where("e.user_id=? and e.kind<>'generation' and e.id>u.credits_seen", id).
		Order("e.id desc").Limit(20).Scan(&entries).Error
	return entries, err
}

// SeeCredits marks the credits up to this entry as seen.
func (s *Store) SeeCredits(ctx context.Context, id, upTo int64) error {
	return s.db.WithContext(ctx).Exec(`update users set credits_seen=greatest(credits_seen,
(select coalesce(max(id),0) from wallet_entries where user_id=? and id<=?)) where id=?`, id, upTo, id).Error
}
