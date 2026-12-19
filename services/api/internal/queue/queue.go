// Package queue connects the request queue in Postgres with AI workers through RabbitMQ.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/evyz/litematic-ai/services/api/internal/plan"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

const (
	requests = "generation.requests"
	results  = "generation.results"
	cancels  = "generation.cancel" // fanout exchange, every worker gets a copy

	// Workers is how many requests run at once. There is one GPU and one worker.
	Workers = 1
	// jobTimeout is longer than the own time limit of a worker, see services/ai/app/worker.py.
	jobTimeout = 15 * time.Minute
	checkEvery = 2 * time.Second
	retryAfter = 3 * time.Second
)

type Queue struct {
	store  *store.Store
	url    string
	online atomic.Bool
	wake   chan struct{}
	cancel chan string
	// OnChange is called when a request or the state of the workers has changed. Set it before Run.
	OnChange func()
}

func New(s *store.Store, url string) *Queue {
	return &Queue{store: s, url: url, wake: make(chan struct{}, 1), cancel: make(chan string, 16), OnChange: func() {}}
}

// Online tells whether a worker is connected and its model is ready.
func (q *Queue) Online() bool { return q.online.Load() }

// Changed is called after the queue in the database has changed.
func (q *Queue) Changed() {
	q.OnChange()
	select {
	case q.wake <- struct{}{}:
	default: // a check is already planned
	}
}

// StopWorker asks the worker to drop a request it is busy with. If RabbitMQ is not available,
// the worker finishes it in vain, and the result is ignored.
func (q *Queue) StopWorker(id string) {
	select {
	case q.cancel <- id:
	default:
	}
}

// Run works until ctx is done. Without RabbitMQ the rest of the API works, and requests wait.
func (q *Queue) Run(ctx context.Context) {
	failed := false
	for ctx.Err() == nil {
		err := q.session(ctx, func() { failed = false })
		q.setOnline(false)
		if ctx.Err() != nil {
			return
		}
		if !failed {
			slog.Error("RabbitMQ is unavailable, trying again", "err", err)
			failed = true
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryAfter):
		}
	}
}

func (q *Queue) setOnline(online bool) {
	if q.online.Swap(online) != online {
		q.OnChange()
	}
}

func (q *Queue) session(ctx context.Context, connected func()) error {
	conn, err := amqp.Dial(q.url)
	if err != nil {
		return err
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	// Quorum queues survive a restart and count failed deliveries.
	args := amqp.Table{"x-queue-type": "quorum", "x-delivery-limit": 3}
	for _, name := range []string{requests, results} {
		if _, err := ch.QueueDeclare(name, true, false, false, false, args); err != nil {
			return err
		}
	}
	if err := ch.ExchangeDeclare(cancels, "fanout", true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.Confirm(false); err != nil {
		return err
	}
	answers, err := ch.Consume(results, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	connected()
	slog.Info("connected to RabbitMQ")

	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		if err := q.dispatch(ctx, ch); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-q.wake:
		case id := <-q.cancel:
			if err := publish(ctx, ch, cancels, "", map[string]string{"id": id}, 0); err != nil {
				return err
			}
		case message, ok := <-answers:
			if !ok {
				return errors.New("connection is closed")
			}
			if err := q.finish(ctx, message); err != nil {
				return err
			}
		}
	}
}

// dispatch gives work to a free worker. Requests wait in Postgres until then, so that users can
// still reorder and cancel them.
func (q *Queue) dispatch(ctx context.Context, ch *amqp.Channel) error {
	stale, err := q.store.FailStale(ctx, jobTimeout)
	if err != nil {
		return err
	}
	if stale > 0 {
		q.OnChange()
	}
	state, err := ch.QueueDeclarePassive(requests, true, false, false, false, nil)
	if err != nil {
		return err
	}
	q.setOnline(state.Consumers > 0)
	if state.Consumers == 0 {
		return nil
	}
	started, err := q.store.StartNext(ctx, Workers, func(task store.Task) error {
		return publish(ctx, ch, "", requests, task, jobTimeout)
	})
	if started {
		q.OnChange()
	}
	return err
}

func (q *Queue) finish(ctx context.Context, message amqp.Delivery) error {
	var result store.Result
	if err := json.Unmarshal(message.Body, &result); err != nil {
		slog.Error("broken answer of a worker", "err", err)
		return message.Ack(false)
	}
	if result.Error == "" {
		if err := check(result.Plan); err != nil {
			result.Error = "The model returned a plan that cannot be built: " + err.Error()
		}
	}
	// The message is acknowledged after the commit. A repeated one changes nothing.
	if err := q.store.Finish(ctx, result); err != nil {
		return err
	}
	q.OnChange()
	return message.Ack(false)
}

func check(data []byte) error {
	p, err := plan.Parse(data)
	if err != nil {
		return err
	}
	_, err = plan.Build(p)
	return err
}

func publish(ctx context.Context, ch *amqp.Channel, exchange, key string, body any, ttl time.Duration) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	message := amqp.Publishing{ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: data}
	if ttl > 0 {
		message.Expiration = strconv.FormatInt(ttl.Milliseconds(), 10)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	confirmation, err := ch.PublishWithDeferredConfirmWithContext(ctx, exchange, key, false, false, message)
	if err != nil {
		return err
	}
	ok, err := confirmation.WaitContext(ctx)
	if err == nil && !ok {
		err = errors.New("RabbitMQ did not accept a message")
	}
	return err
}
