package win

import (
	"context"
	"sync"
)

// queue is an unbounded hand-off from a Win32 message-loop thread to a Go channel: push never
// blocks, so a stalled consumer can never stall the message loop (and with it the WinEvent
// hooks), and no window event is dropped while someone listens.
type queue[T any] struct {
	ctx     context.Context
	mu      sync.Mutex
	pending []T
	closed  bool
	wake    chan struct{}
	out     chan T
}

func newQueue[T any](ctx context.Context) *queue[T] {
	q := &queue[T]{ctx: ctx, wake: make(chan struct{}, 1), out: make(chan T)}
	// run ends, and closes out, after [queue.close] once everything pushed was delivered. When ctx
	// is done the consumer is gone, so what is pending is dropped, but out still closes only after
	// [queue.close]: by then the pushing thread has cleaned up.
	go q.run()
	return q
}

func (q *queue[T]) push(v T) {
	q.mu.Lock()
	q.pending = append(q.pending, v)
	q.mu.Unlock()
	q.signal()
}

func (q *queue[T]) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

func (q *queue[T]) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue[T]) take() ([]T, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	batch := q.pending
	q.pending = nil
	return batch, q.closed
}

func (q *queue[T]) run() {
	defer close(q.out)
	for {
		select {
		case <-q.wake:
		case <-q.ctx.Done():
			q.discard()
			return
		}
		for {
			batch, closed := q.take()
			if len(batch) == 0 {
				if closed {
					return
				}
				break
			}
			for _, v := range batch {
				select {
				case q.out <- v:
				case <-q.ctx.Done():
					q.discard()
					return
				}
			}
		}
	}
}

func (q *queue[T]) discard() {
	for {
		if _, closed := q.take(); closed {
			return
		}
		<-q.wake
	}
}
