// +build consulent

package xds

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestServer_Check_Enterprise(t *testing.T) {

	tests := []struct {
		name        string
		source      structs.ServiceID
		dest        structs.ServiceID
		authzResult connectAuthzResult
		wantErr     bool
		wantErrCode codes.Code
		wantDenied  bool
		wantReason  string
	}{
		{
			name:   "namespaced",
			source: structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			dest:   structs.NewServiceID("db", &structs.EnterpriseMeta{Namespace: "bar"}),
			authzResult: connectAuthzResult{
				authz:  true,
				reason: "default allow",
				m:      nil,
				err:    nil,
				validate: func(req *structs.ConnectAuthorizeRequest) error {
					if req.EnterpriseMeta.Namespace != "bar" {
						return fmt.Errorf("The server didn't pass through the namespace")
					}
					return nil
				},
			},
			wantDenied: false,
			wantReason: "default allow",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := "my-real-acl-token"
			logger := testutil.Logger(t)
			mgr := newTestManager(t)

			// Setup expected auth result against that token no lock as no other
			// goroutine is touching this yet.
			mgr.authz[token] = tt.authzResult

			aclResolve := func(id string) (acl.Authorizer, error) {
				return nil, nil
			}
			envoy := NewTestEnvoy(t, "web-sidecar-proxy", token)
			defer envoy.Close()

			s := Server{
				Logger:       logger,
				CfgMgr:       mgr,
				Authz:        mgr,
				ResolveToken: aclResolve,
			}
			s.Initialize()

			// Create a context with the correct token
			ctx := metadata.NewIncomingContext(context.Background(),
				metadata.Pairs("x-consul-token", token))

			r := TestCheckRequest_Enterprise(t, tt.source, tt.dest)
			resp, err := s.Check(ctx, r)
			// Denied is not an error
			if tt.wantErr {
				require.Error(t, err)
				grpcStatus := status.Convert(err)
				require.Equal(t, tt.wantErrCode, grpcStatus.Code())
				require.Nil(t, resp)
				return
			}
			require.NoError(t, err)
			if tt.wantDenied {
				require.Equal(t, int32(codes.PermissionDenied), resp.Status.Code)
			} else {
				require.Equal(t, int32(codes.OK), resp.Status.Code)
			}
			require.Contains(t, resp.Status.Message, tt.wantReason)
		})
	}
}
