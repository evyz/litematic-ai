package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	StatusQueued   = "queued"
	StatusRunning  = "running"
	StatusDone     = "done"
	StatusFailed   = "failed"
	StatusCanceled = "canceled"

	// MaxActive is how many requests of one user may wait or run at the same time.
	MaxActive = 5
	maxTitle  = 60
	chatLimit = 100
	// queueLock is an advisory lock for everything that depends on the order of the queue.
	queueLock = 7001
)

var (
	ErrChatBusy  = errors.New("this chat is still waiting for an answer")
	ErrNotAuthor = errors.New("only the author can change this chat")
	ErrQueueFull = errors.New("you already have 5 requests in the queue")
	ErrBadRating = errors.New("a rating is 1, -1 or 0")
	ErrNotRated  = errors.New("only a finished build can be rated")
)

type Chat struct {
	ID        string    `gorm:"default:gen_random_uuid()" json:"id"`
	MapID     string    `json:"mapId"`
	UserID    int64     `json:"-"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Author is a name. Only the author writes to the chat and pays, others read it and place its builds.
	Author string `gorm:"->" json:"author"`
	Mine   bool   `gorm:"->" json:"mine"`
}

type Generation struct {
	ReservedTokens int64      `json:"-"`
	ID             string     `gorm:"default:gen_random_uuid()" json:"id"`
	ChatID         string     `json:"-"`
	Prompt         string     `json:"prompt"`
	Status         string     `gorm:"default:queued" json:"status"`
	Plan           []byte     `json:"-"`
	Error          string     `json:"error"`
	Model          string     `json:"model"`
	InputTokens    int        `json:"inputTokens"`
	OutputTokens   int        `json:"outputTokens"`
	Attempts       int        `json:"attempts"`
	Rating         int        `json:"rating"`
	CreatedAt      time.Time  `json:"createdAt"`
	StartedAt      *time.Time `json:"startedAt"`
	FinishedAt     *time.Time `json:"finishedAt"`
}

// Job is a waiting or running request of the user.
type Job struct {
	ID       string `json:"id"`
	ChatID   string `json:"chatId"`
	MapID    string `json:"mapId"`
	MapName  string `json:"mapName"`
	Prompt   string `json:"prompt"`
	Status   string `json:"status"`
	Position int64  `json:"-"`
	// Ahead counts requests of all users that run or will run earlier.
	Ahead int `json:"ahead"`
}

// Task is what a worker needs to know about a request.
type Task struct {
	Budget int64  `json:"budget"`
	ID     string `json:"id"`
	Prompt string `json:"prompt"`
	// The last successful answer of the chat, so that "make it taller" works.
	Previous *PreviousTask `json:"previous"`
}

type PreviousTask struct {
	Prompt string          `json:"prompt"`
	Plan   json.RawMessage `json:"plan"`
}

// Result is the answer of a worker.
type Result struct {
	ID           string          `json:"id"`
	Plan         json.RawMessage `json:"plan"`
	Error        string          `json:"error"`
	Model        string          `json:"model"`
	InputTokens  int             `json:"inputTokens"`
	OutputTokens int             `json:"outputTokens"`
	Attempts     int             `json:"attempts"`
	// Log is stored as it is. Older workers do not send it.
	Log json.RawMessage `json:"log"`
}

func withAuthor(db *gorm.DB, userID int64) *gorm.DB {
	return db.Select("chats.*, users.name as author, chats.user_id = ? as mine", userID).
		Joins("join users on users.id = chats.user_id")
}

// Chats returns chats of a project: first the user's own, then the others, the last used first.
func (s *Store) Chats(ctx context.Context, userID int64, mapID string) ([]Chat, error) {
	chats := []Chat{}
	err := withAuthor(s.db.WithContext(ctx), userID).Where("map_id = ? and chats.deleted_at is null", mapID).
		Order("mine desc, updated_at desc").Limit(chatLimit).Find(&chats).Error
	return chats, err
}

// findChat finds a chat in any project the user can open.
func findChat(db *gorm.DB, userID int64, id string) (Chat, error) {
	var chat Chat
	if _, err := uuid.Parse(id); err != nil {
		return chat, ErrNotFound
	}
	err := db.Where("chats.id = ? and chats.deleted_at is null and map_id in (select map_id from map_access where user_id = ?)", id, userID).
		Take(&chat).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return chat, ErrNotFound
	}
	return chat, err
}

func (s *Store) Chat(ctx context.Context, userID int64, id string) (Chat, []Generation, error) {
	chat, err := findChat(withAuthor(s.db.WithContext(ctx), userID), userID, id)
	if err != nil {
		return chat, nil, err
	}
	generations := []Generation{}
	err = s.db.WithContext(ctx).Omit("plan").Where("chat_id = ?", id).Order("created_at").Find(&generations).Error
	return chat, generations, err
}

// Generation finds a request in any project the user can open.
func (s *Store) Generation(ctx context.Context, userID int64, id string) (Generation, error) {
	return findGeneration(s.db.WithContext(ctx).Where(`chat_id in (
		select c.id from chats c join map_access a on a.map_id = c.map_id where a.user_id = ? and c.deleted_at is null)`, userID), id)
}

// DeleteChat hides a chat of the user and returns its unfinished requests, which must be canceled.
// Builds that are already placed stay on the map.
func (s *Store) DeleteChat(ctx context.Context, userID int64, id string) ([]string, error) {
	var active []string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Continue locks the chat too, so no new request can come after this.
		chat, err := findChat(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, id)
		if err != nil {
			return err
		}
		if chat.UserID != userID {
			return ErrNotAuthor
		}
		if err := tx.Model(&chat).Update("deleted_at", time.Now()).Error; err != nil {
			return err
		}
		return tx.Model(&Generation{}).Where("chat_id = ? and status in ('queued', 'running')", id).Pluck("id", &active).Error
	})
	return active, err
}

// Rate sets how the author of the chat likes a finished answer: 1, -1, or 0 to take the rating back.
func (s *Store) Rate(ctx context.Context, userID int64, id string, rating int) error {
	if rating < -1 || rating > 1 {
		return ErrBadRating
	}
	g, err := s.Generation(ctx, userID, id)
	if err != nil {
		return err
	}
	var author int64
	if err := s.db.WithContext(ctx).Raw("select user_id from chats where id = ?", g.ChatID).Scan(&author).Error; err != nil {
		return err
	}
	if author != userID {
		return ErrNotAuthor
	}
	res := s.db.WithContext(ctx).Model(&Generation{}).Where("id = ? and status = ?", id, StatusDone).
		Updates(map[string]any{"rating": rating, "rated_at": time.Now()})
	if res.Error == nil && res.RowsAffected == 0 {
		return ErrNotRated
	}
	return res.Error
}

func findGeneration(db *gorm.DB, id string) (Generation, error) {
	var g Generation
	if _, err := uuid.Parse(id); err != nil {
		return g, ErrNotFound
	}
	err := db.Where("id = ?", id).Take(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return g, ErrNotFound
	}
	return g, err
}

// StartChat creates a chat in a project together with its first request.
func (s *Store) StartChat(ctx context.Context, userID int64, mapID, prompt string) (Chat, error) {
	chat := Chat{MapID: mapID, UserID: userID, Title: title(prompt)}
	err := s.reserve(ctx, userID, func(tx *gorm.DB, budget int64) error {
		if _, err := findMap(keepMap(tx), userID, mapID); err != nil {
			return err
		}
		if err := tx.Create(&chat).Error; err != nil {
			return err
		}
		return enqueue(tx, budget, userID, chat.ID, prompt)
	})
	return chat, err
}

// Continue adds a request to a chat. The chat must not have an unfinished one.
func (s *Store) Continue(ctx context.Context, userID int64, chatID, prompt string) error {
	return s.reserve(ctx, userID, func(tx *gorm.DB, budget int64) error {
		chat, err := findChat(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, chatID)
		if err != nil {
			return err
		}
		if chat.UserID != userID {
			return ErrNotAuthor
		}
		if _, err := findMap(keepMap(tx), userID, chat.MapID); err != nil {
			return err
		}
		var active int64
		err = tx.Model(&Generation{}).Where("chat_id = ? and status in ('queued', 'running')", chatID).Count(&active).Error
		if err != nil {
			return err
		}
		if active > 0 {
			return ErrChatBusy
		}
		if err := enqueue(tx, budget, userID, chatID, prompt); err != nil {
			return err
		}
		return tx.Model(&chat).Update("updated_at", time.Now()).Error
	})
}

// A request holds up to maxBudget tokens until it is finished.
// minBudget is enough for one full attempt: about 2700 tokens of instructions and the answer.
const (
	minBudget = 6000
	maxBudget = 12000
)

func (s *Store) reserve(ctx context.Context, userID int64, create func(*gorm.DB, int64) error) error {
	return s.walletTx(ctx, userID, func(tx *gorm.DB, w Wallet) (bool, error) {
		budget := min(w.Balance-w.Reserved, maxBudget)
		if budget < minBudget {
			return false, ErrFunds
		}
		if err := create(tx, budget); err != nil {
			return false, err
		}
		return true, tx.Exec("update users set reserved=reserved+? where id=?", budget, userID).Error
	})
}

func enqueue(tx *gorm.DB, budget, userID int64, chatID, prompt string) error {
	var active int64
	err := tx.Raw(`select count(*) from generations g join chats c on c.id = g.chat_id
		where c.user_id = ? and g.status in ('queued', 'running')`, userID).Scan(&active).Error
	if err != nil {
		return err
	}
	if active >= MaxActive {
		return ErrQueueFull
	}
	return tx.Omit("plan").Create(&Generation{ReservedTokens: budget, ChatID: chatID, Prompt: prompt}).Error
}

func title(prompt string) string {
	runes := []rune(prompt)
	if len(runes) <= maxTitle {
		return prompt
	}
	return string(runes[:maxTitle-1]) + "…"
}

// Jobs returns unfinished requests of the user in the order they will run.
func (s *Store) Jobs(ctx context.Context, userID int64) ([]Job, error) {
	return jobs(s.db.WithContext(ctx), userID)
}

func jobs(db *gorm.DB, userID int64) ([]Job, error) {
	out := []Job{}
	err := db.Raw(`
		select g.id, g.chat_id, g.prompt, g.status, g.position, g.ahead, m.id as map_id, m.name as map_name
		from (
			select *, row_number() over (order by status = 'queued', position) - 1 as ahead
			from generations where status in ('queued', 'running')
		) g
		join chats c on c.id = g.chat_id join maps m on m.id = c.map_id
		where c.user_id = ? order by g.ahead`, userID).Scan(&out).Error
	return out, err
}

func lockQueue(tx *gorm.DB) error {
	return tx.Exec("select pg_advisory_xact_lock(?)", queueLock).Error
}

// Reorder changes the order of the user's own waiting requests. They swap the places they already
// have, so nobody else moves. A request that has started meanwhile is ignored, a missing one goes last.
func (s *Store) Reorder(ctx context.Context, userID int64, ids []string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockQueue(tx); err != nil {
			return err
		}
		active, err := jobs(tx, userID)
		if err != nil {
			return err
		}
		waiting := slices.DeleteFunc(active, func(j Job) bool { return j.Status != StatusQueued })
		places := make([]int64, len(waiting))
		for i, job := range waiting {
			places[i] = job.Position
		}
		rank := func(job Job) int {
			if i := slices.Index(ids, job.ID); i >= 0 {
				return i
			}
			return len(ids)
		}
		slices.SortStableFunc(waiting, func(a, b Job) int { return rank(a) - rank(b) })
		for i, job := range waiting {
			if job.Position == places[i] {
				continue
			}
			if err := tx.Exec("update generations set position = ? where id = ?", places[i], job.ID).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// Cancel works only for the author. It returns whether a worker was already busy with the request.
func (s *Store) Cancel(ctx context.Context, userID int64, id string) (wasRunning bool, err error) {
	return s.settle(ctx, userID, id, map[string]any{"status": StatusCanceled}, nil)
}

// StartNext marks the first waiting request as running and publishes it, unless all workers are busy.
// If publishing fails, the request stays in the queue.
func (s *Store) StartNext(ctx context.Context, workers int, publish func(Task) error) (started bool, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockQueue(tx); err != nil {
			return err
		}
		var running int64
		if err := tx.Model(&Generation{}).Where("status = 'running'").Count(&running).Error; err != nil {
			return err
		}
		if running >= int64(workers) {
			return nil
		}
		var g Generation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("status = 'queued'").Order("position").Take(&g).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		task := Task{Budget: g.ReservedTokens, ID: g.ID, Prompt: g.Prompt}
		var previous Generation
		err = tx.Where("chat_id = ? and status = 'done'", g.ChatID).Order("created_at desc").Take(&previous).Error
		if err == nil {
			task.Previous = &PreviousTask{previous.Prompt, previous.Plan}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		err = tx.Model(&Generation{}).Where("id = ?", g.ID).
			Updates(map[string]any{"status": StatusRunning, "started_at": time.Now()}).Error
		if err != nil {
			return err
		}
		if err := publish(task); err != nil {
			return err
		}
		started = true
		return nil
	})
	return started && err == nil, err
}

// Finish saves the answer. It is ignored if the request was canceled or already has an answer,
// because RabbitMQ may deliver a message twice.
func (s *Store) Finish(ctx context.Context, r Result) error {
	if _, err := uuid.Parse(r.ID); err != nil {
		return nil
	}
	values := map[string]any{
		"status": StatusDone, "error": r.Error, "model": r.Model, "attempts": r.Attempts,
		"input_tokens": r.InputTokens, "output_tokens": r.OutputTokens,
	}
	if json.Valid(r.Log) && bytes.HasPrefix(bytes.TrimSpace(r.Log), []byte("[")) {
		values["log"] = gorm.Expr("?::jsonb", string(r.Log))
	}
	if r.Error == "" {
		values["plan"] = gorm.Expr("?::jsonb", string(r.Plan))
	} else {
		values["status"] = StatusFailed
	}
	_, err := s.settle(ctx, 0, r.ID, values, nil)
	return err
}

// The author of the chat pays, even if they have lost access to the project meanwhile.
// Find them without row locks. Always lock the wallet before the generation.
func (s *Store) settle(ctx context.Context, userID int64, id string, values map[string]any, cutoff *time.Time) (bool, error) {
	if userID == 0 {
		res := s.db.WithContext(ctx).Raw(`select c.user_id from generations g join chats c on c.id=g.chat_id where g.id=?`, id).Scan(&userID)
		if res.Error != nil || res.RowsAffected == 0 {
			return false, res.Error
		}
	}
	running := false
	err := s.walletTx(ctx, userID, func(tx *gorm.DB, w Wallet) (bool, error) {
		g, err := findGeneration(tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("chat_id in (select id from chats where user_id = ?)", userID), id)
		if err != nil {
			return false, err
		}
		q := tx.Model(&Generation{}).Where("id=?", id)
		if values["status"] == StatusCanceled {
			q = q.Where("status in ('queued','running')")
		} else {
			q = q.Where("status='running'")
		}
		if cutoff != nil {
			q = q.Where("started_at < ?", *cutoff)
		}
		values["finished_at"] = time.Now()
		res := q.Updates(values)
		if res.Error != nil || res.RowsAffected == 0 {
			return false, res.Error
		}
		running = g.Status == StatusRunning
		var charge int64
		if values["status"] == StatusDone {
			used := int64(values["input_tokens"].(int)) + int64(values["output_tokens"].(int))
			charge = min(used, g.ReservedTokens)
			if used > charge {
				slog.Warn("generation exceeded budget", "id", id, "used", used, "budget", charge)
			}
		}
		if err := tx.Exec("update users set reserved=reserved-?,balance=balance-? where id=?", g.ReservedTokens, charge, userID).Error; err != nil {
			return false, err
		}
		if values["status"] == StatusDone {
			return true, tx.Exec("insert into wallet_entries(user_id,kind,tokens,balance_after,generation_id) values (?,'generation',?,?,?)", userID, -charge, w.Balance-charge, id).Error
		}
		return true, nil
	})
	return running && err == nil, err
}

func (s *Store) FailStale(ctx context.Context, after time.Duration) (int64, error) {
	cutoff := time.Now().Add(-after)
	var ids []string
	if err := s.db.WithContext(ctx).Model(&Generation{}).Where("status='running' and started_at < ?", cutoff).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	var count int64
	for _, id := range ids {
		changed, err := s.settle(ctx, 0, id, map[string]any{"status": StatusFailed, "error": "The AI service did not answer in time"}, &cutoff)
		if err != nil {
			return count, err
		}
		if changed {
			count++
		}
	}
	return count, nil
}
