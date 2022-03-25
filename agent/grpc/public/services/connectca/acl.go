package connectca

import (
	"context"

	"google.golang.org/grpc/metadata"
)

const metadataKeyACLToken = "x-consul-token"

func getACLToken(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}

	tokens := md.Get(metadataKeyACLToken)
	if len(tokens) == 0 {
		return ""
	}
	return tokens[0]
}
