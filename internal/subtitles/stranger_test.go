package subtitles

import (
	"context"
	"testing"
)

type fakeShared struct {
	human, machine *SubFile
	asked          []bool
}

func (f *fakeShared) Lookup(_ context.Context, _ Meta, _ string, machine bool, _ int) *SubFile {
	f.asked = append(f.asked, machine)
	if machine {
		return f.machine
	}
	return f.human
}

func TestSharedSubtitlesComeFirstByAPersonAndLateByAMachine(t *testing.T) {
	human := &SubFile{Ext: ".srt", Text: "human"}
	machine := &SubFile{Ext: ".srt", Text: "machine", Machine: true}
	// A provider that has nothing.
	empty := func() Provider { return &fakeProvider{} }

	shared := &fakeShared{human: human, machine: machine}
	r := &Resolver{Language: "de", Shared: shared, Provider: empty()}
	got, err := r.FindReplacement(t.Context(), Meta{Title: "Film"}, 0)
	if err != nil || got != human || len(shared.asked) != 1 {
		t.Errorf("person: got %+v, %v", got, err)
	}

	for _, provider := range []Provider{nil, empty()} {
		shared = &fakeShared{machine: machine}
		r = &Resolver{Language: "de", Shared: shared, Provider: provider}
		got, err = r.FindReplacement(t.Context(), Meta{Title: "Film"}, 0)
		if err != nil || got != machine {
			t.Errorf("machine: got %+v, %v", got, err)
		}
		got, err = r.FindReplacement(t.Context(), Meta{Title: "Film", NoTranslation: true}, 0)
		if err != nil || got != nil {
			t.Errorf("no translation: got %+v, %v", got, err)
		}
	}
}
