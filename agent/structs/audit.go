//go:build consulent

package structs

type AuditHashRequest struct {
	Input string
}

type AuditHashResponse struct {
	Hash string
}
