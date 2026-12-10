package alerts

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLearn(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	old := now.Add(-30 * 24 * time.Hour)
	s := &State{Agents: old, Others: old, Known: map[string]time.Time{}, Used: map[string]bool{}}
	for i, c := range []struct {
		u    Use
		news bool
	}{
		{Use{Token: "A", Who: "codex"}, false}, // the key's first use
		{Use{Token: "A", Who: "codex"}, false},
		{Use{Token: "A", Who: "cursor"}, true},
		{Use{Token: "A", Who: "cursor"}, false},
		{Use{Token: "A", From: "make"}, true},
		{Use{Token: "A", From: "Terminal", Window: true}, true},
		{Use{Token: "B", From: "Terminal", Window: true}, false}, // the app is known by now
		{Use{Token: "B", From: "make"}, true},
		{Use{Token: "C", From: "npm install", Why: "x"}, true}, // worth a look even for a new key
		{Use{Token: "C", From: "npm install", Why: "x"}, false},
	} {
		if got := s.Learn(c.u, now); got != c.news {
			t.Errorf("%d %+v: %v", i, c.u, got)
		}
	}
	s.Others = now // still learning about programs, not about agents
	if s.Learn(Use{Token: "A", From: "ruby"}, now) || !s.Learn(Use{Token: "A", Who: "amp"}, now) || !s.Learn(Use{Token: "A", From: "x", Why: "y"}, now) {
		t.Error("learning")
	}
}

func TestRefusalsCountUp(t *testing.T) {
	now := time.Now()
	s := &State{}
	it := Item{Kind: "refused", At: now, Who: "codex", Tokens: []string{"A"}, Why: "off-limits"}
	if !s.Tell(it) || s.Tell(it) || s.Items[0].Count != 2 {
		t.Errorf("%+v", s.Items)
	}
	if it.At = now.Add(25 * time.Hour); !s.Tell(it) {
		t.Error("a day later it is news again")
	}
}

func TestRefusalsPushNothingOut(t *testing.T) {
	s := &State{}
	s.Tell(Item{ID: "x", Kind: "new"})
	for i := range 3 * keepItems {
		s.Tell(Item{ID: "r", Kind: "refused", Folder: string(rune('a' + i))})
		s.trim()
	}
	if len(s.Items) != keepItems || s.Items[0].ID != "x" {
		t.Errorf("%d %+v", len(s.Items), s.Items[0])
	}
	for range 2 * keepItems {
		s.Tell(Item{ID: "n", Kind: "new"})
	}
	if s.trim(); len(s.Items) != keepItems {
		t.Errorf("%d", len(s.Items))
	}
}

func TestUpdateTogether(t *testing.T) {
	p := filepath.Join(t.TempDir(), "alerts.json")
	first := func() *State { return &State{Known: map[string]time.Time{}, Used: map[string]bool{}} }
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Busy is what a command gets rather than waiting; on a slow machine twelve at once can take that long.
			err := ErrBusy
			for try := 0; errors.Is(err, ErrBusy) && try < 50; try++ {
				err = Update(p, first, func(s *State) bool { return s.Tell(Item{ID: string(rune('a' + i)), Kind: "new"}) })
			}
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if s, err := Load(p); err != nil || len(s.Items) != 12 {
		t.Errorf("%v %+v", err, s)
	}
}

// A key's hosts: the first days only learn; later a new host is news, once.
func TestLearnHost(t *testing.T) {
	s := &State{Known: map[string]time.Time{}, Used: map[string]bool{}}
	now := time.Now()
	if s.LearnHost("K", "a.example", now) || s.LearnHost("K", "b.example", now.Add(time.Hour)) {
		t.Fatal("news while learning")
	}
	later := now.Add(Learning + time.Hour)
	if s.LearnHost("K", "a.example", later) {
		t.Fatal("a known host was news")
	}
	if !s.LearnHost("K", "c.example", later) || s.LearnHost("K", "c.example", later) {
		t.Fatal("a new host: news once")
	}
	if s.LearnHost("OTHER", "c.example", later) {
		t.Fatal("another key starts learning of its own")
	}
}
