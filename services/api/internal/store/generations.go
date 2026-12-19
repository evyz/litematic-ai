package store

import (
	"context"
	"encoding/json"
	"errors"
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
	ErrQueueFull = errors.New("you already have 5 requests in the queue")
)

type Chat struct {
	ID        string    `gorm:"default:gen_random_uuid()" json:"id"`
	MapID     string    `json:"mapId"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Generation struct {
	ID           string     `gorm:"default:gen_random_uuid()" json:"id"`
	ChatID       string     `json:"-"`
	Prompt       string     `json:"prompt"`
	Status       string     `gorm:"default:queued" json:"status"`
	Plan         []byte     `json:"-"`
	Error        string     `json:"error"`
	Model        string     `json:"model"`
	InputTokens  int        `json:"inputTokens"`
	OutputTokens int        `json:"outputTokens"`
	Attempts     int        `json:"attempts"`
	CreatedAt    time.Time  `json:"createdAt"`
	StartedAt    *time.Time `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt"`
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
}

// Chats returns chats of a project, the last used first.
func (s *Store) Chats(ctx context.Context, mapID string) ([]Chat, error) {
	chats := []Chat{}
	err := s.db.WithContext(ctx).Where("map_id = ?", mapID).
		Order("updated_at desc").Limit(chatLimit).Find(&chats).Error
	return chats, err
}

func findChat(db *gorm.DB, userID int64, id string) (Chat, error) {
	var chat Chat
	if _, err := uuid.Parse(id); err != nil {
		return chat, ErrNotFound
	}
	err := db.Where("id = ? and map_id in (select id from maps where user_id = ?)", id, userID).Take(&chat).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return chat, ErrNotFound
	}
	return chat, err
}

func (s *Store) Chat(ctx context.Context, userID int64, id string) (Chat, []Generation, error) {
	chat, err := findChat(s.db.WithContext(ctx), userID, id)
	if err != nil {
		return chat, nil, err
	}
	generations := []Generation{}
	err = s.db.WithContext(ctx).Omit("plan").Where("chat_id = ?", id).Order("created_at").Find(&generations).Error
	return chat, generations, err
}

func (s *Store) Generation(ctx context.Context, userID int64, id string) (Generation, error) {
	return findGeneration(s.db.WithContext(ctx), userID, id)
}

func findGeneration(db *gorm.DB, userID int64, id string) (Generation, error) {
	var g Generation
	if _, err := uuid.Parse(id); err != nil {
		return g, ErrNotFound
	}
	err := db.Where(`id = ? and chat_id in (
		select c.id from chats c join maps m on m.id = c.map_id where m.user_id = ?)`, id, userID).Take(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return g, ErrNotFound
	}
	return g, err
}

// StartChat creates a chat in a project together with its first request.
func (s *Store) StartChat(ctx context.Context, userID int64, mapID, prompt string) (Chat, error) {
	chat := Chat{MapID: mapID, Title: title(prompt)}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := findMap(tx, userID, mapID); err != nil {
			return err
		}
		if err := tx.Create(&chat).Error; err != nil {
			return err
		}
		return enqueue(tx, userID, chat.ID, prompt)
	})
	return chat, err
}

// Continue adds a request to a chat. The chat must not have an unfinished one.
func (s *Store) Continue(ctx context.Context, userID int64, chatID, prompt string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		chat, err := findChat(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, chatID)
		if err != nil {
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
		if err := enqueue(tx, userID, chatID, prompt); err != nil {
			return err
		}
		return tx.Model(&chat).Update("updated_at", time.Now()).Error
	})
}

func enqueue(tx *gorm.DB, userID int64, chatID, prompt string) error {
	// The lock makes parallel requests of one user wait, otherwise they could pass the limit together.
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Take(&User{}, userID).Error; err != nil {
		return err
	}
	var active int64
	err := tx.Raw(`select count(*) from generations g join chats c on c.id = g.chat_id join maps m on m.id = c.map_id
		where m.user_id = ? and g.status in ('queued', 'running')`, userID).Scan(&active).Error
	if err != nil {
		return err
	}
	if active >= MaxActive {
		return ErrQueueFull
	}
	return tx.Omit("plan").Create(&Generation{ChatID: chatID, Prompt: prompt}).Error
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
		where m.user_id = ? order by g.ahead`, userID).Scan(&out).Error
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

// Cancel returns whether a worker was already busy with the request.
func (s *Store) Cancel(ctx context.Context, userID int64, id string) (wasRunning bool, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		g, err := findGeneration(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, id)
		if err != nil {
			return err
		}
		if g.Status != StatusQueued && g.Status != StatusRunning {
			return nil
		}
		wasRunning = g.Status == StatusRunning
		return tx.Model(&Generation{}).Where("id = ?", id).
			Updates(map[string]any{"status": StatusCanceled, "finished_at": time.Now()}).Error
	})
	return wasRunning, err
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
		task := Task{ID: g.ID, Prompt: g.Prompt}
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
		"input_tokens": r.InputTokens, "output_tokens": r.OutputTokens, "finished_at": time.Now(),
	}
	if r.Error == "" {
		values["plan"] = gorm.Expr("?::jsonb", string(r.Plan))
	} else {
		values["status"] = StatusFailed
	}
	return s.db.WithContext(ctx).Model(&Generation{}).
		Where("id = ? and status = 'running'", r.ID).Updates(values).Error
}

// FailStale gives up on requests whose worker has disappeared.
func (s *Store) FailStale(ctx context.Context, after time.Duration) (int64, error) {
	result := s.db.WithContext(ctx).Model(&Generation{}).
		Where("status = 'running' and started_at < ?", time.Now().Add(-after)).
		Updates(map[string]any{
			"status": StatusFailed, "error": "The AI service did not answer in time", "finished_at": time.Now(),
		})
	return result.RowsAffected, result.Error
}
