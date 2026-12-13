package yamux

import "testing"

func aggregateBackedUnits(a *aggregateWindow) (backed, total int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for slab := a.slabs; slab != nil; slab = slab.next {
		for i := range slab.chunks {
			total++
			if slab.chunks[i].buf != nil {
				backed++
			}
		}
	}
	return backed, total
}

func TestAggregatePoolAttachesPayloadStorageOnFirstUseAndReusesIt(t *testing.T) {
	session := newAggregateUnitSession(nil)
	a := session.aggregate
	wantTotal := int(testAggregateInitial / AggregateWindowUnitSize)
	if backed, total := aggregateBackedUnits(a); backed != 0 || total != wantTotal {
		t.Fatalf("idle pool backed=%d total=%d, want 0 of %d", backed, total, wantTotal)
	}

	borrow := func(units uint32) (head, tail *aggregateChunk) {
		t.Helper()
		head, tail, got, err := session.borrowAggregateChunks(units * AggregateWindowUnitSize)
		if err != nil || got != units {
			t.Fatalf("borrow %d units: got=%d err=%v", units, got, err)
		}
		seen := 0
		for chunk := head; chunk != nil; chunk = chunk.next {
			if len(chunk.buf) != int(AggregateWindowUnitSize) || cap(chunk.buf) != int(AggregateWindowUnitSize) {
				t.Fatalf("chunk storage len=%d cap=%d, want one exact unit", len(chunk.buf), cap(chunk.buf))
			}
			seen++
		}
		if seen != int(units) {
			t.Fatalf("borrowed chain has %d chunks, want %d", seen, units)
		}
		return head, tail
	}

	// Repeated frames of one size cycle the same chunks: storage stays at the
	// most ever held at once.
	for i := 0; i < 64; i++ {
		head, tail := borrow(8)
		session.returnAggregateChunks(nil, head, tail, 8, false, false, false)
	}
	if backed, _ := aggregateBackedUnits(a); backed != 8 {
		t.Fatalf("backed units after cycling one frame = %d, want 8", backed)
	}

	// Holding more at once backs only the additional chunks, and chunks that
	// already have storage keep it.
	firstHead, firstTail := borrow(8)
	kept := firstHead.buf
	secondHead, secondTail := borrow(3)
	if backed, _ := aggregateBackedUnits(a); backed != 11 {
		t.Fatalf("backed units with 11 held = %d, want 11", backed)
	}
	if &firstHead.buf[0] != &kept[0] {
		t.Fatal("a backed chunk changed its storage")
	}
	for a, b := firstHead, secondHead; b != nil; a, b = a.next, b.next {
		if &a.buf[0] == &b.buf[0] {
			t.Fatal("two borrowed chunks share storage")
		}
	}
	session.returnAggregateChunks(nil, secondHead, secondTail, 3, false, false, false)
	session.returnAggregateChunks(nil, firstHead, firstTail, 8, false, false, false)

	free, total := a.freeUnits, a.totalUnits
	if free != total || int(total) != wantTotal {
		t.Fatalf("pool free=%d total=%d, want all %d units free", free, total, wantTotal)
	}
	if backed, _ := aggregateBackedUnits(a); backed != 11 {
		t.Fatalf("backed units after return = %d, want the high-water mark 11", backed)
	}
}
