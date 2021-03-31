// +build consulent

package pbtenant

const (
	// TODO(tenants): update default
	DefaultName  string = ""
	WildcardName string = "*"
)

func (msg *Tenant) IsActive() bool {
	return msg.DeletedAt == nil || msg.DeletedAt.IsZero()
}
