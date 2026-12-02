package pool

import (
	"sync"
	"testing"
)

type testObject struct {
	value  int
	resets int
}

func (o *testObject) Reset() {
	o.value = 0
	o.resets++
}

func TestGetCreatesObject(t *testing.T) {
	p := New(func() *testObject { return &testObject{value: 42} })
	if got := p.Get(); got.value != 42 {
		t.Errorf("Get().value = %d, want 42", got.value)
	}
}

func TestPutResetsObject(t *testing.T) {
	p := New(func() *testObject { return &testObject{} })
	object := &testObject{value: 42}
	p.Put(object)
	if object.value != 0 || object.resets != 1 {
		t.Errorf("after Put: value = %d, resets = %d; want 0, 1", object.value, object.resets)
	}
}

func TestConcurrentGetPut(t *testing.T) {
	p := New(func() *testObject { return &testObject{} })
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				object := p.Get()
				if object.value != 0 {
					t.Errorf("Get().value = %d, want 0", object.value)
				}
				object.value = 42
				p.Put(object)
			}
		}()
	}
	wg.Wait()
}
