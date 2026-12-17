package pool

import "sync"

// Pool хранит объекты для повторного использования и не должен копироваться после использования.
type Pool[T interface{ Reset() }] struct {
	pool sync.Pool
}

// New создаёт пул с фабрикой объектов для пустого пула.
func New[T interface{ Reset() }](factory func() T) *Pool[T] {
	return &Pool[T]{pool: sync.Pool{New: func() any { return factory() }}}
}

// Get возвращает объект из пула или созданный фабрикой.
func (p *Pool[T]) Get() T {
	return p.pool.Get().(T)
}

// Put сбрасывает объект и возвращает его в пул.
func (p *Pool[T]) Put(value T) {
	value.Reset()
	p.pool.Put(value)
}
