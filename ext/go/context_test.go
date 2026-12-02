package ext

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNopUIDropsEffectsAndDeniesConfirm(t *testing.T) {
	var u UI = NopUI{}

	assert.NotPanics(t, func() { u.Notify("hello", "info") })
	assert.NotPanics(t, func() { u.SetStatus("build", "running") })
	assert.False(t, u.Confirm("Continue?", "Proceed with the run"))
	assert.Equal(t, ConfirmReply{}, u.ConfirmOpts(ConfirmRequest{Title: "t", Message: "m", Danger: true}))
	assert.Equal(t, SelectReply{}, u.Select(SelectRequest{Title: "pick", Options: []string{"one"}}))
	assert.Equal(t, InputReply{}, u.Input(InputRequest{Title: "token"}))
	assert.NotPanics(t, func() { u.Progress(ProgressRequest{Key: "build", Label: "Building"}) })
}
