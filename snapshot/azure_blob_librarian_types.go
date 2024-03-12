//go:build consulent

package snapshot

import (
	"github.com/Azure/go-autorest/autorest/azure"

	"github.com/hashicorp/go-hclog"
)

// AzureBlobLibrarianConfig configures an AzureBlob librarian.
type AzureBlobLibrarianConfig struct {
	AccountName   string
	AccountKey    string
	ContainerName string
	Environment   string
	// LastUpdatedBy keeps track of the source of the last update to this config.
	LastUpdatedBy string
}

// AzureBlobLibrarian stores snapshots in Azure's Blob Storage.
type AzureBlobLibrarian struct {
	// config is the configuration of the librarian as given at create time.
	config      *AzureBlobLibrarianConfig
	environment azure.Environment
	logger      hclog.Logger
}
