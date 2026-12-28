package wake

import (
	"testing"
	"time"
)

type fake struct {
	wall time.Time
	up   time.Duration
}

func (f *fake) clock() (time.Time, time.Duration) { return f.wall, f.up }
func (f *fake) awake(d time.Duration)             { f.wall, f.up = f.wall.Add(d), f.up+d }
func (f *fake) asleep(d time.Duration)            { f.wall = f.wall.Add(d) }

func TestWatchTellsSleepFromTimePassing(t *testing.T) {
	f := &fake{wall: time.Date(2026, 12, 28, 23, 0, 0, 0, time.UTC)}
	w := New(f.clock)
	f.awake(3 * time.Hour)
	if _, _, slept := w.Look(); slept {
		t.Fatal("time passing while awake is not sleep")
	}
	f.asleep(5 * time.Second)
	if _, _, slept := w.Look(); slept {
		t.Fatal("a clock that is set right by a few seconds is not sleep")
	}
	f.asleep(-time.Hour)
	if _, _, slept := w.Look(); slept {
		t.Fatal("a clock that is set back is not sleep")
	}
	fell := f.wall
	f.asleep(8 * time.Hour)
	up, nap, slept := w.Look()
	if !slept || !nap.Began.Equal(fell) || nap.Woke != up {
		t.Fatalf("after a night: %v %+v at %v, want it to have begun at %v", slept, nap, up, fell)
	}
}

func TestNapsOfOneNightAreOne(t *testing.T) {
	f := &fake{wall: time.Date(2026, 12, 28, 23, 0, 0, 0, time.UTC)}
	w := New(f.clock)
	fell := f.wall
	for range 3 {
		f.asleep(time.Hour)
		w.Look()
		f.awake(time.Minute)
		w.Look()
	}
	_, nap, _ := w.Look()
	if !nap.Began.Equal(fell) {
		t.Fatalf("began %v, want the first time it fell asleep, %v", nap.Began, fell)
	}
	f.awake(time.Hour)
	w.Look()
	fell = f.wall
	f.asleep(time.Hour)
	if _, nap, _ := w.Look(); !nap.Began.Equal(fell) {
		t.Fatalf("a nap after an hour's work began %v, want %v", nap.Began, fell)
	}
}

func TestSystemClockGoesOn(t *testing.T) {
	c := System()
	w1, u1 := c()
	time.Sleep(5 * time.Millisecond)
	w2, u2 := c()
	if !w2.After(w1) || u2 <= u1 {
		t.Fatalf("clock stands still: %v %v, %v %v", w1, w2, u1, u2)
	}
	if _, _, slept := New(c).Look(); slept {
		t.Fatal("slept between two lines")
	}
}
