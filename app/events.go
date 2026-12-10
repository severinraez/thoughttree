package app

import "sync"

// broker fans out change notifications per topic: an idea ID, or an agent's
// key for its transcript. Notifications carry no data: a subscriber re-reads
// what it shows. Publishing never blocks; a subscriber that has not yet read
// the last notification gets no second one, which is enough to tell it
// something changed.
type broker struct {
	mu   sync.Mutex
	next int
	subs map[string]map[int]chan struct{} // topic → subscriber ID → channel
}

func newBroker() *broker {
	return &broker{subs: make(map[string]map[int]chan struct{})}
}

// subscribe returns a channel that receives a value after changes to the
// topic, and a function that ends the subscription. The channel is not
// closed.
func (b *broker) subscribe(topic string) (<-chan struct{}, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.next
	b.next++
	ch := make(chan struct{}, 1)
	if b.subs[topic] == nil {
		b.subs[topic] = make(map[int]chan struct{})
	}
	b.subs[topic][id] = ch
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.subs[topic], id)
			if len(b.subs[topic]) == 0 {
				delete(b.subs, topic)
			}
		})
	}
}

// watched reports whether anybody is subscribed to any topic.
func (b *broker) watched() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs) > 0
}

// publishAll notifies the subscribers of all topics without blocking.
func (b *broker) publishAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for topic := range b.subs {
		b.publishLocked(topic)
	}
}

// publish notifies the topic's subscribers without blocking.
func (b *broker) publish(topic string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.publishLocked(topic)
}

func (b *broker) publishLocked(topic string) {
	for _, ch := range b.subs[topic] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
