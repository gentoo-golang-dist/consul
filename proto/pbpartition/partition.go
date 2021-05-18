// +build consulent

package pbpartition

const (
	// TODO(partitions): update default
	DefaultName  string = ""
	WildcardName string = "*"
)

func (msg *AdminPartition) IsActive() bool {
	if msg == nil {
		return false
	}
	return msg.DeletedAt == nil || msg.DeletedAt.IsZero()
}
