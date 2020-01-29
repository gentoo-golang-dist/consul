// +build consulent

package snapshot

import (
	"github.com/hashicorp/go-hclog"
)

// AzureBlobLibrarianConfig configures an AzureBlob librarian.
type AzureBlobLibrarianConfig struct {
	AccountName   string
	AccountKey    string
	ContainerName string
}

// AzureBlobLibrarian stores snapshots in Azure's Blob Storage.
type AzureBlobLibrarian struct {
	// config is the configuration of the librarian as given at create time.
	config *AzureBlobLibrarianConfig
	logger hclog.Logger
}
