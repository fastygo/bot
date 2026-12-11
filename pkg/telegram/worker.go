package telegram

import (
	"context"
	"sync"

	"github.com/go-telegram/bot/models"
)

// updateJob is a webhook update waiting for a worker.
type updateJob struct {
	ctx    context.Context
	update *models.Update
}

type workerPool struct {
	jobs   chan updateJob
	handle func(ctx context.Context, u *models.Update)
	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

func newWorkerPool(parent context.Context, size, workers int, handle func(context.Context, *models.Update)) *workerPool {
	if size <= 0 {
		size = 64
	}
	if workers <= 0 {
		workers = DefaultWorkers
	}
	ctx, cancel := context.WithCancel(parent)
	p := &workerPool{
		jobs:   make(chan updateJob, size),
		handle: handle,
		ctx:    ctx,
		cancel: cancel,
	}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.loop()
	}
	return p
}

func (p *workerPool) loop() {
	defer p.wg.Done()
	for {
		select {
		case <-p.ctx.Done():
			for {
				select {
				case job := <-p.jobs:
					p.handle(context.Background(), job.update)
				default:
					return
				}
			}
		case job := <-p.jobs:
			p.handle(job.ctx, job.update)
		}
	}
}

// enqueue applies backpressure: it waits until a slot is free, the request
// context is done, or the pool is shutting down.
func (p *workerPool) enqueue(ctx context.Context, u *models.Update) error {
	job := updateJob{ctx: context.Background(), update: u}
	select {
	case p.jobs <- job:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-p.ctx.Done():
		return context.Canceled
	}
}

func (p *workerPool) shutdown(ctx context.Context) error {
	p.once.Do(func() {
		p.cancel()
	})
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *workerPool) depth() int {
	if p == nil {
		return 0
	}
	return len(p.jobs)
}
