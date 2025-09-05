//go:build consulent && !solaris

package snapshot

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blob"
	"github.com/Azure/go-autorest/autorest/azure"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/logging"
)

func makeConsulKey(id SnapshotID) *string {
	snapshotString := fmt.Sprintf("consul-%d.snap", id)
	return &snapshotString
}

// NewAzureBlobLibrarian returns a new local librarian for the given path.
func NewAzureBlobLibrarian(config *AzureBlobLibrarianConfig, logger hclog.Logger) (*AzureBlobLibrarian, error) {
	env, err := azure.EnvironmentFromName(config.Environment)
	if err != nil {
		return nil, fmt.Errorf("Error looking up environment: %v", err)
	}

	serviceURL := fmt.Sprintf("https://%s.blob.core.windows.net/", config.AccountName)

	var client *azblob.Client
	switch {
	case config.AccountKey != "":
		credential, err := azblob.NewSharedKeyCredential(config.AccountName, config.AccountKey)
		if err != nil {
			return nil, err
		}

		client, err = azblob.NewClientWithSharedKeyCredential(serviceURL, credential, nil)
		if err != nil {
			return nil, err
		}
	case config.SvcPrincipalID != "" && config.SvcPrincipalSecret != "" && config.TenantID != "":
		credential, err := azidentity.NewClientSecretCredential(config.TenantID, config.SvcPrincipalID, config.SvcPrincipalSecret, nil)
		if err != nil {
			return nil, err
		}

		client, err = azblob.NewClient(serviceURL, credential, nil)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("account key or service principal credentials must be provided")
	}

	return &AzureBlobLibrarian{
		client:      client.ServiceClient().NewContainerClient(config.ContainerName),
		config:      config,
		environment: env,
		logger:      logger.Named(logging.Azure),
	}, nil
}

// See Librarian.
func (l *AzureBlobLibrarian) Create(id SnapshotID, snap *os.File) error {
	// Do a creation call to the bucket for SnapshotID
	ctx := context.Background()
	filename := makeConsulKey(id)

	_, err := l.client.NewBlockBlobClient(*filename).Upload(ctx, snap, nil)
	if err != nil {
		l.logger.Error("Attempt to upload to Azure Blob failed", "error", err)
		return err
	}

	l.logger.Info("Upload of file to Azure Blob Storage successful", "filename", *filename)
	return nil
}

// See Librarian.
func (l *AzureBlobLibrarian) Delete(id SnapshotID) error {
	ctx := context.Background()
	filename := makeConsulKey(id)

	var deleteSnapshots = azblob.DeleteSnapshotsOptionTypeInclude

	_, err := l.client.NewBlockBlobClient(*filename).Delete(ctx, &blob.DeleteOptions{
		DeleteSnapshots: &deleteSnapshots,
	})
	if err != nil {
		l.logger.Error("Attempt to delete Azure Blob failed", "error", err)
		return err
	}

	l.logger.Info("Deletion of older snapshot in Azure Blob storage successful", "filename", *filename)
	return nil
}

// See Librarian.
func (l *AzureBlobLibrarian) List() (SnapshotIDs, error) {
	// Do a fetch call to the bucket for SnapshotIDs

	var ids SnapshotIDs
	ctx := context.Background()

	pager := l.client.NewListBlobsFlatPager(&azblob.ListBlobsFlatOptions{})

	for pager.More() {
		resp, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		for _, blobInfo := range resp.Segment.BlobItems {
			if blobInfo.Name == nil {
				continue
			}

			m := keyRegExp.FindStringSubmatch(*blobInfo.Name)
			if m == nil {
				continue
			}

			var id int64
			if id, err = strconv.ParseInt(m[1], 10, 64); err != nil {
				return nil, fmt.Errorf("bad snapshot key %q: %v", *blobInfo.Name, err)
			}
			ids = append(ids, SnapshotID(id))
		}
	}

	return ids, nil
}

// See Librarian.
func (l *AzureBlobLibrarian) RotationEnabled() bool {
	return true
}

func (l *AzureBlobLibrarian) String() string {
	return fmt.Sprintf(
		"Azure Blob Storage -> Environment: %q Account Name: %q Container Name: %q",
		l.config.Environment, l.config.AccountName, l.config.ContainerName,
	)
}
