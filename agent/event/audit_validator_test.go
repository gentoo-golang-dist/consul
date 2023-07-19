//go:build consulent
// +build consulent

package event

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/eventlogger"
	"github.com/hashicorp/go-hclog"
)

var testTime = time.Now()

func TestAuditValidator_Process(t *testing.T) {
	type fields struct {
		log hclog.Logger
	}
	type args struct {
		ctx context.Context
		e   *eventlogger.Event
	}
	tests := []struct {
		name    string
		fields  fields
		args    args
		want    *eventlogger.Event
		wantErr bool
	}{
		{
			name: "passes valid required fields",
			args: args{
				e: &eventlogger.Event{
					Type:      "audit",
					CreatedAt: testTime,
					Payload: AuditPayload{
						ID:        "1dd8a68b-714d-4b7a-8599-c8bd98a032b2",
						Version:   VBeta,
						Type:      HTTPEvent,
						Timestamp: testTime,
						Auth: &Auth{
							AccessorID: "8002d310-ff53-b9bc-920f-a0152766dc68",
						},
						Request: &Request{
							Operation: "GET",
							Endpoint:  "/v1/kv/test",
						},
					},
				},
			},
			want: &eventlogger.Event{
				Type:      "audit",
				CreatedAt: testTime,
				Payload: AuditPayload{
					ID:        "1dd8a68b-714d-4b7a-8599-c8bd98a032b2",
					Version:   VBeta,
					Type:      HTTPEvent,
					Timestamp: testTime,
					Auth: &Auth{
						AccessorID: "8002d310-ff53-b9bc-920f-a0152766dc68",
					},
					Request: &Request{
						Operation: "GET",
						Endpoint:  "/v1/kv/test",
					},
				},
			},
			wantErr: false,
		},
		{
			name: "rejects invalid required fields",
			args: args{
				e: &eventlogger.Event{
					Type:      "audit",
					CreatedAt: testTime,
					Payload: AuditPayload{
						ID:        "",
						Version:   "-1",
						Type:      "abc123",
						Timestamp: testTime,
						Auth: &Auth{
							AccessorID:  "",
							Description: "",
							CreateTime:  nil,
							Global:      false,
							Type:        "",
							Namespace:   "",
							AuthMethod:  "",
							Error:       "",
							Policies:    nil,
							Roles:       nil,
						},
						Request: &Request{
							Operation:   "",
							Endpoint:    "",
							ID:          "",
							Namespace:   "",
							RemoteAddr:  "",
							UserAgent:   "",
							NodeMeta:    nil,
							Host:        "",
							RequestURI:  "",
							QueryParams: nil,
						},
					},
				},
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "permits failing optional fields",
			args: args{
				e: &eventlogger.Event{
					Type:      "audit",
					CreatedAt: testTime,
					Payload: AuditPayload{
						ID:        "1dd8a68b-714d-4b7a-8599-c8bd98a032b2",
						Version:   VBeta,
						Type:      HTTPEvent,
						Timestamp: testTime,
						Auth: &Auth{
							AccessorID:  "8002d310-ff53-b9bc-920f-a0152766dc68",
							Description: "hello",
							CreateTime:  &time.Time{},
							Global:      false,
							Type:        "",
							Namespace:   "",
							AuthMethod:  "",
							Error:       "",
							Policies: []structs.ACLTokenPolicyLink{
								{
									ID:   "",
									Name: "",
								},
							},
							Roles: []structs.ACLTokenRoleLink{
								{
									ID:   "",
									Name: "",
								},
							},
						},
						Request: &Request{
							Operation:   "GET",
							Endpoint:    "/v1/kv/test",
							ID:          "",
							Namespace:   "",
							RemoteAddr:  "",
							UserAgent:   "",
							NodeMeta:    nil,
							Host:        "",
							RequestURI:  "",
							QueryParams: nil,
						},
						Stage: "foobarbaz",
					},
				},
			},
			want: &eventlogger.Event{
				Type:      "audit",
				CreatedAt: testTime,
				Payload: AuditPayload{
					ID:        "1dd8a68b-714d-4b7a-8599-c8bd98a032b2",
					Version:   VBeta,
					Type:      HTTPEvent,
					Timestamp: testTime,
					Auth: &Auth{
						AccessorID:  "8002d310-ff53-b9bc-920f-a0152766dc68",
						Description: "hello",
						CreateTime:  &time.Time{},
						Global:      false,
						Type:        "",
						Namespace:   "",
						AuthMethod:  "",
						Error:       "",
						Policies: []structs.ACLTokenPolicyLink{
							{
								ID:   "",
								Name: "",
							},
						},
						Roles: []structs.ACLTokenRoleLink{
							{
								ID:   "",
								Name: "",
							},
						},
					},
					Request: &Request{
						Operation:   "GET",
						Endpoint:    "/v1/kv/test",
						ID:          "",
						Namespace:   "",
						RemoteAddr:  "",
						UserAgent:   "",
						NodeMeta:    nil,
						Host:        "",
						RequestURI:  "",
						QueryParams: nil,
					},
					Stage: "foobarbaz",
				},
			},
			wantErr: true,
		},
		{
			name: "passes for RPCEvent despite missing some fields",
			args: args{
				e: &eventlogger.Event{
					Type:      "audit",
					CreatedAt: testTime,
					Payload: AuditPayload{
						ID:        "1rr8a68b-714d-4b7a-8599-c8bd98a032b2",
						Version:   V1,
						Type:      RPCEvent,
						Timestamp: testTime,
						Auth:      nil,
						Request: &Request{
							Operation: "Catalog.Register",
							Endpoint:  "",
						},
						Stage: StageComplete,
					},
				},
			},
			want: &eventlogger.Event{
				Type:      "audit",
				CreatedAt: testTime,
				Payload: AuditPayload{
					ID:        "1rr8a68b-714d-4b7a-8599-c8bd98a032b2",
					Version:   V1,
					Type:      RPCEvent,
					Timestamp: testTime,
					Auth:      nil,
					Request: &Request{
						Operation: "Catalog.Register",
						Endpoint:  "",
					},
					Stage: StageComplete,
				},
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			n := &AuditValidator{
				log: hclog.New(&hclog.LoggerOptions{}),
			}
			got, err := n.Process(tt.args.ctx, tt.args.e)
			if (err != nil) != tt.wantErr {
				t.Errorf("Process() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Process() got = %v, want %v", got, tt.want)
			}
		})
	}
}
