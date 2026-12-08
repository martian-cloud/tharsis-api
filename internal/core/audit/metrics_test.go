package audit

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

func counterValue(t *testing.T, counter prometheus.Counter) float64 {
	var m dto.Metric
	require.NoError(t, counter.Write(&m))
	return m.GetCounter().GetValue()
}

func TestRecordAppendedEvents(t *testing.T) {
	login := appendedEventsTotal.WithLabelValues(string(ActionServiceAccountLogin), string(ActorTypeServiceAccount), string(OutcomeResultSuccess), "false")
	adminDeactivate := appendedEventsTotal.WithLabelValues(string(ActionUserAdminModeDeactivate), string(ActorTypeUser), string(OutcomeResultSuccess), "true")

	loginBefore := counterValue(t, login)
	adminBefore := counterValue(t, adminDeactivate)

	RecordAppendedEvents([]models.AuditEvent{
		{Action: string(ActionServiceAccountLogin), ActorType: string(ActorTypeServiceAccount), OutcomeResult: string(OutcomeResultSuccess)},
		{Action: string(ActionServiceAccountLogin), ActorType: string(ActorTypeServiceAccount), OutcomeResult: string(OutcomeResultSuccess)},
		{Action: string(ActionUserAdminModeDeactivate), ActorType: string(ActorTypeUser), OutcomeResult: string(OutcomeResultSuccess), AdminMode: true},
	})

	assert.Equal(t, loginBefore+2, counterValue(t, login))
	assert.Equal(t, adminBefore+1, counterValue(t, adminDeactivate))

	// Nothing to count is a no-op.
	RecordAppendedEvents(nil)
	assert.Equal(t, loginBefore+2, counterValue(t, login))
}
