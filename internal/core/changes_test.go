package core

import "testing"

type overlapStore struct {
	completed []*Contract
}

func (s *overlapStore) EnsureLayout() error                    { return nil }
func (s *overlapStore) Save(*Contract) (string, error)         { return "", nil }
func (s *overlapStore) Get(string) (*Contract, string, error)  { return nil, "", nil }
func (s *overlapStore) Peek(string) (*Contract, string, error) { return nil, "", nil }
func (s *overlapStore) Delete(string) error                    { return nil }
func (s *overlapStore) List(bucket string) ([]*Contract, error) {
	if bucket == "completed" {
		return s.completed, nil
	}
	return nil, nil
}

func TestOverlappingComparesParsedTimes(t *testing.T) {
	current := &Contract{
		TaskID: "current",
		History: []HistoryEntry{{
			At: "2026-01-01T12:00:00.1Z",
		}},
	}
	earlier := &Contract{
		TaskID: "earlier",
		History: []HistoryEntry{{
			At: "2026-01-01T12:00:00Z",
		}},
	}
	later := &Contract{
		TaskID: "later",
		History: []HistoryEntry{{
			At: "2026-01-01T12:00:00.15Z",
		}},
	}
	svc := &TaskService{Store: &overlapStore{completed: []*Contract{earlier, later}}}

	got, err := svc.overlapping(current)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TaskID != later.TaskID {
		t.Fatalf("got %+v", got)
	}
}
