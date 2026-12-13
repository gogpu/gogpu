package input

import (
	"sync"
	"testing"
)

// Scroll added by the platform thread while the game loop advances frames is
// never lost: every delta lands in exactly one frame's Scroll.
func TestMouseScrollNotLostAcrossConcurrentFrames(t *testing.T) {
	var m MouseState
	const writers, perWriter = 4, 2000
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				m.SetScroll(1, 2)
			}
		}()
	}
	done := make(chan struct{})
	var sumX, sumY float32
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			m.UpdateFrame()
			x, y := m.Scroll()
			sumX, sumY = sumX+x, sumY+y
		}
	}()
	wg.Wait()
	<-done
	m.UpdateFrame()
	x, y := m.Scroll()
	sumX, sumY = sumX+x, sumY+y
	if want := float32(writers * perWriter); sumX != want || sumY != 2*want {
		t.Fatalf("scroll summed over frames = (%v, %v), want (%v, %v)", sumX, sumY, want, 2*want)
	}
}

// Position is read as a whole: a reader never sees x from one SetPosition and
// y from another.
func TestMousePositionReadWhole(t *testing.T) {
	var m MouseState
	stop := make(chan struct{})
	go func() {
		for i := float32(0); ; i++ {
			select {
			case <-stop:
				return
			default:
				m.SetPosition(i, -i)
			}
		}
	}()
	for i := 0; i < 100000; i++ {
		if x, y := m.Position(); x != -y {
			close(stop)
			t.Fatalf("torn position read: (%v, %v)", x, y)
		}
	}
	close(stop)
}
