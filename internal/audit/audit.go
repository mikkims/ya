package audit

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
)

// Event описывает событие аудита.
type Event struct {
	// Timestamp время события в секундах Unix.
	Timestamp int64 `json:"ts"`
	// Action задаёт действие: shorten для создания URL, follow для перехода.
	Action string `json:"action"`
	// UserID идентификатор пользователя.
	UserID string `json:"user_id"`
	// URL исходный URL.
	URL string `json:"url"`
}

// Observer принимает события аудита.
type Observer interface {
	// Observe передаёт событие получателю с указанным контекстом.
	Observe(context.Context, Event) error
	// Name возвращает имя получателя.
	Name() string
}

// Publisher передаёт события наблюдателям.
type Publisher struct {
	mu      sync.Mutex
	closed  bool
	workers []*receiver
	cancel  context.CancelFunc
	logger  zerolog.Logger
}

type receiver struct {
	observer Observer
	queue    chan Event
	done     chan struct{}
	dropped  atomic.Uint64
}

// NewPublisher запускает очередь на 100 событий и один worker для каждого наблюдателя.
// Владелец должен вызвать Close перед закрытием ресурсов наблюдателей.
func NewPublisher(logger zerolog.Logger, observers ...Observer) *Publisher {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Publisher{cancel: cancel, logger: logger}
	for _, observer := range observers {
		r := &receiver{observer: observer, queue: make(chan Event, 100), done: make(chan struct{})}
		p.workers = append(p.workers, r)
		go p.run(ctx, r)
	}
	return p
}

func (p *Publisher) run(ctx context.Context, r *receiver) {
	defer close(r.done)
	var canceled uint64
	defer func() {
		if canceled > 0 {
			p.logger.Warn().Str("receiver", r.observer.Name()).Uint64("count", canceled).Msg("audit events dropped: delivery canceled")
		}
		if n := r.dropped.Swap(0); n > 0 {
			p.logger.Warn().Str("receiver", r.observer.Name()).Uint64("count", n).Msg("audit events dropped: queue full")
		}
	}()
	for event := range r.queue {
		if ctx.Err() != nil {
			canceled++
			continue
		}
		if err := r.observer.Observe(ctx, event); err != nil {
			p.logger.Error().Str("receiver", r.observer.Name()).AnErr("err", err).Msg("audit delivery failed")
		}
		if n := r.dropped.Swap(0); n > 0 {
			p.logger.Warn().Str("receiver", r.observer.Name()).Uint64("count", n).Msg("audit events dropped: queue full")
		}
	}
}

// Publish добавляет событие в очереди без ожидания доставки; отмена ctx на доставку не влияет.
// Переполненная очередь отбрасывает новое событие; вызов на nil Publisher допустим.
func (p *Publisher) Publish(_ context.Context, event Event) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	for _, r := range p.workers {
		select {
		case r.queue <- event:
		default:
			r.dropped.Add(1)
		}
	}
}

// Close прекращает приём и ожидает доставки, а при истечении ctx отменяет её.
// Перед возвратом Close ожидает остановки workers для безопасного закрытия их ресурсов.
// Наблюдатели должны реагировать на отмену; файловый системный вызов может задержать остановку.
func (p *Publisher) Close(ctx context.Context) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		for _, r := range p.workers {
			close(r.queue)
		}
	}
	p.mu.Unlock()
	for _, r := range p.workers {
		select {
		case <-r.done:
		case <-ctx.Done():
			p.cancel()
			for _, worker := range p.workers {
				<-worker.done
			}
			return ctx.Err()
		}
	}
	p.cancel()
	return nil
}
