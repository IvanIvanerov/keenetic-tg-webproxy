package tui

import (
	"testing"
	"time"
)

func TestModelApplyComputesRatesAndHistory(t *testing.T) {
	m := NewModel(Options{Refresh: time.Second})
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	m.Apply(sampleData(base, 1))
	m.Apply(sampleData(base.Add(time.Second), 2))
	if len(m.history) != 2 {
		t.Fatalf("history = %d, want 2", len(m.history))
	}
	first, second := m.history[0], m.history[1]
	if first.RelayDownRate != 0 || first.IngressDownRate != 0 {
		t.Fatalf("first sample should have zero rates: %+v", first)
	}
	// sampleData multiplies relay bytes by mult: 20 MiB, 40 MiB -> delta 20 MiB/s.
	if got, want := second.RelayDownRate, float64(20*1024*1024); got != want {
		t.Fatalf("relay down rate = %v, want %v", got, want)
	}
	if got, want := second.IngressDownRate, float64(10*1024*1024); got != want {
		t.Fatalf("ingress down rate = %v, want %v", got, want)
	}
	if second.RelaySessions != 2 || second.WSActive != 2 || second.RawActive != 1 {
		t.Fatalf("sample gauges = %+v", second)
	}
}

func TestModelHistoryIsCapped(t *testing.T) {
	m := NewModel(Options{Refresh: time.Second})
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for i := 0; i < maxHistory+25; i++ {
		m.Apply(sampleData(base.Add(time.Duration(i)*time.Second), uint64(i+1)))
	}
	if len(m.history) != maxHistory {
		t.Fatalf("history length = %d, want %d", len(m.history), maxHistory)
	}
	if !m.history[len(m.history)-1].Time.Equal(base.Add(time.Duration(maxHistory+24) * time.Second)) {
		t.Fatalf("history did not keep newest samples")
	}
}

func TestModelCounterResetDoesNotProduceNegativeRate(t *testing.T) {
	m := NewModel(Options{Refresh: time.Second})
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	m.Apply(sampleData(base, 5))
	m.Apply(sampleData(base.Add(time.Second), 1)) // service restarted: counters dropped
	last := m.history[len(m.history)-1]
	if last.RelayUpRate != 0 || last.RelayDownRate != 0 || last.IngressUpRate != 0 {
		t.Fatalf("counter reset should produce zero rate: %+v", last)
	}
}

func TestModelStaleDataAndRecovery(t *testing.T) {
	m := NewModel(Options{Refresh: time.Second})
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	m.Apply(sampleData(base, 1))
	if !m.IsHealthy() {
		t.Fatal("sample data should be healthy")
	}
	m.Apply(Data{CollectedAt: base.Add(time.Second), IngressError: "connection refused", RelayError: "connection refused", ReadyError: "connection refused"})
	if m.data.Ingress == nil || !m.data.IngressStale || !m.data.RelayStale {
		t.Fatalf("last good data should be preserved and marked stale: %+v", m.data)
	}
	if m.IsHealthy() {
		t.Fatal("stale data must not be healthy")
	}
	if len(m.history) != 1 {
		t.Fatalf("stale refresh should not add history samples: %d", len(m.history))
	}
	m.Apply(sampleData(base.Add(2*time.Second), 2))
	if !m.IsHealthy() || m.data.IngressStale || len(m.history) != 2 {
		t.Fatalf("model did not recover after fresh data: healthy=%v history=%d", m.IsHealthy(), len(m.history))
	}
}

func TestModelNavigationAndHandleKey(t *testing.T) {
	m := populatedModel(t, 100, 30)
	m.tab = tabSessions
	if quit, refresh := m.HandleKey("down"); quit || refresh {
		t.Fatalf("down returned quit=%v refresh=%v", quit, refresh)
	}
	if m.selected[tabSessions] != 1 {
		t.Fatalf("selected = %d, want 1", m.selected[tabSessions])
	}
	m.HandleKey("down")
	if m.selected[tabSessions] != 1 {
		t.Fatalf("selection should clamp at last row, got %d", m.selected[tabSessions])
	}
	m.HandleKey("up")
	if m.selected[tabSessions] != 0 {
		t.Fatalf("selected after up = %d", m.selected[tabSessions])
	}
	m.HandleKey("3")
	if m.tab != tabClients {
		t.Fatalf("tab = %d, want clients", m.tab)
	}
	m.HandleKey("tab")
	if m.tab != tabTraffic {
		t.Fatalf("tab after tab = %d", m.tab)
	}
	m.HandleKey("backtab")
	if m.tab != tabClients {
		t.Fatalf("tab after backtab = %d", m.tab)
	}
	if quit, _ := m.HandleKey("p"); quit {
		t.Fatal("p should not quit")
	}
	if !m.Paused() {
		t.Fatal("p should pause")
	}
	m.HandleKey("p")
	if m.Paused() {
		t.Fatal("second p should unpause")
	}
	if _, refresh := m.HandleKey("r"); !refresh {
		t.Fatal("r should request refresh")
	}
	if quit, _ := m.HandleKey("q"); !quit {
		t.Fatal("q should quit")
	}
	if quit, _ := m.HandleKey("ctrl+c"); !quit {
		t.Fatal("ctrl+c should quit")
	}
}

func TestModelScrollingNonListTab(t *testing.T) {
	m := populatedModel(t, 100, 24)
	m.tab = tabSystem
	m.Render() // computes maxOffset
	if m.maxOffset[tabSystem] == 0 {
		t.Fatal("expected System tab to be scrollable at 24 rows")
	}
	m.HandleKey("end")
	if m.offset[tabSystem] != m.maxOffset[tabSystem] {
		t.Fatalf("end offset = %d, want %d", m.offset[tabSystem], m.maxOffset[tabSystem])
	}
	m.HandleKey("home")
	if m.offset[tabSystem] != 0 {
		t.Fatalf("home offset = %d, want 0", m.offset[tabSystem])
	}
	m.HandleKey("pgdn")
	if m.offset[tabSystem] == 0 {
		t.Fatal("pgdn should scroll")
	}
}

func TestModelPausedApplyIgnoredByRunNotByModel(t *testing.T) {
	m := populatedModel(t, 100, 30)
	// Apply itself always updates; Run() is responsible for not calling Apply
	// while paused. Verify HandleKey("p") toggles the flag used by Run.
	m.HandleKey("p")
	if !m.Paused() {
		t.Fatal("expected paused")
	}
}
