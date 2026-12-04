package app

import "sync"

// broker fans out change notifications per idea. Notifications carry no
// data: a subscriber re-reads what it shows. Publishing never blocks; a
// subscriber that has not yet read the last notification gets no second
// one, which is enough to tell it something changed.
type broker struct {
	mu   sync.Mutex
	next int
	subs map[string]map[int]chan struct{} // idea ID → subscriber ID → channel
}

func newBroker() *broker {
	return &broker{subs: make(map[string]map[int]chan struct{})}
}

// subscribe returns a channel that receives a value after changes to the
// idea, and a function that ends the subscription. The channel is not
// closed.
func (b *broker) subscribe(ideaID string) (<-chan struct{}, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.next
	b.next++
	ch := make(chan struct{}, 1)
	if b.subs[ideaID] == nil {
		b.subs[ideaID] = make(map[int]chan struct{})
	}
	b.subs[ideaID][id] = ch
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.subs[ideaID], id)
			if len(b.subs[ideaID]) == 0 {
				delete(b.subs, ideaID)
			}
		})
	}
}

// publish notifies the idea's subscribers without blocking.
func (b *broker) publish(ideaID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ch := range b.subs[ideaID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
