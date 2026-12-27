package logs

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/hostile"
	"github.com/omniviewdev/systems-console/internal/ui"
)

// TestHostileRemoteTextNeverReachesTheTerminal renders hostile sources, live entries, and history.
func TestHostileRemoteTextNeverReachesTheTerminal(t *testing.T) {
	t.Parallel()
	for index, text := range hostile.Text() {
		result := &v1.LogSourcesResult{Sources: []*v1.LogSource{{}}, Limits: &v1.LogLimits{}}
		hostile.Fill(result, text)
		source := result.GetSources()[0]
		source.Id = "id"
		source.Status = v1.CapabilityStatus_AVAILABLE
		batch := &v1.LogBatch{Started: true, Entries: []*v1.LogEntry{{}}}
		hostile.Fill(batch, text)
		history := &v1.LogHistoryResult{Source: source, Entries: batch.GetEntries()}
		hostile.Fill(history.GetSource(), text)

		model := New(ui.NewTheme(true, true))
		model.Resize(120, 40)
		model.granted = true
		model.sourcesArrived(sourcesResult{result: result})
		check := func(stage string) {
			t.Helper()
			if leak, found := hostile.Leak(model.View().Content); found {
				t.Errorf("variant %d %s leaked %s", index, stage, leak)
			}
		}
		check("sources")
		model.status = text
		model.phase = phaseFollowing
		model.source = source
		model.batchArrived(batchResult{batch: batch})
		check("follow")
		model.batchArrived(batchResult{err: &stubError{text}})
		check("follow failure")
		model.entries, model.phase = nil, phaseHistory
		model.historyArrived(historyResult{result: history, source: history.GetSource()})
		check("history")
		model.fail("sources", &stubError{text})
		model.phase = phaseIdle
		check("failure")
	}
}

type stubError struct{ text string }

func (err *stubError) Error() string { return err.text }
