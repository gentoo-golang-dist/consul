//go:build consulent
// +build consulent

package event

import (
	"context"
	"testing"

	"github.com/hashicorp/eventlogger"
	"github.com/hashicorp/go-hclog"
)

func TestEventer_Write(t *testing.T) {
	type fields struct {
		ctx    context.Context
		broker *eventlogger.Broker
		Log    hclog.InterceptLogger
	}
	type args struct {
		et      eventlogger.EventType
		payload interface{}
	}
	tests := []struct {
		name    string
		fields  fields
		args    args
		wantErr bool
	}{
		// todo(kit): Add test cases.
		{
			name: "tests something",
			fields: fields{
				ctx:    nil,
				broker: &eventlogger.Broker{},
				Log:    nil,
			},
			args: args{
				et:      "",
				payload: nil,
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Eventer{
				ctx:    tt.fields.ctx,
				broker: tt.fields.broker,
				Log:    tt.fields.Log,
			}
			if err := e.Write(tt.args.et, tt.args.payload); (err != nil) != tt.wantErr {
				t.Errorf("Write() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
