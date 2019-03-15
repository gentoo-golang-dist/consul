package snapshot

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/url"
	"strconv"

	"github.com/Azure/azure-storage-blob-go/azblob"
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
	logger *log.Logger
}

// NewAzureBlobLibrarian returns a new local librarian for the given path.
func NewAzureBlobLibrarian(config *AzureBlobLibrarianConfig, logger *log.Logger) (*AzureBlobLibrarian, error) {
	return &AzureBlobLibrarian{config, logger}, nil
}

func makeConsulKey(l *AzureBlobLibrarian, id SnapshotID) *string {
	snapshotString := fmt.Sprintf("consul-%d.snap", id)
	return &snapshotString
}

func getBlockBlobURL(accountName string, accountKey string, containerName string, fileName string) (*azblob.BlockBlobURL, error) {
	u, err := url.Parse(fmt.Sprintf("https://%s.blob.core.windows.net/%s/%s", accountName, containerName, fileName))
	if err != nil {
		return nil, err
	}
	credential, err := azblob.NewSharedKeyCredential(accountName, accountKey)
	if err != nil {
		return nil, err
	}
	blockBlobURL := azblob.NewBlockBlobURL(*u, azblob.NewPipeline(credential, azblob.PipelineOptions{}))
	return &blockBlobURL, nil
}

func getContainerURL(accountName string, accountKey string, containerName string) (*azblob.ContainerURL, error) {
	url, err := url.Parse(fmt.Sprintf("https://%s.blob.core.windows.net/%s", accountName, containerName))
	if err != nil {
		return nil, err
	}
	credential, err := azblob.NewSharedKeyCredential(accountName, accountKey)
	if err != nil {
		return nil, err
	}
	p := azblob.NewPipeline(credential, azblob.PipelineOptions{})
	containerURL := azblob.NewContainerURL(*url, p)

	return &containerURL, nil
}

// See Librarian.
func (l *AzureBlobLibrarian) Create(id SnapshotID, snap io.Reader) error {
	// Do a creation call to the bucket for SnapshotID

	ctx := context.Background()
	filename := makeConsulKey(l, id)

	blockBlobURL, err := getBlockBlobURL(l.config.AccountName, l.config.AccountKey, l.config.ContainerName, *filename)

	if err != nil {
		return err
	}

	// Perform UploadStreamToBlockBlob
	// These defaults are taken from Azure example code:
	// https://github.com/Azure/azure-storage-blob-go/blob/5152f14ace1c6db66bd9cb57840703a8358fa7bc/azblob/zt_examples_test.go#L1126
	// https://godoc.org/github.com/Azure/azure-storage-blob-go/azblob#UploadStreamToBlockBlob
	bufferSize := 2 * 1024 * 1024 // Configure the size of the rotating buffers that are used when uploading
	maxBuffers := 3               // Configure the number of rotating buffers that are used when uploading

	_, err = azblob.UploadStreamToBlockBlob(ctx, snap, *blockBlobURL,
		azblob.UploadStreamToBlockBlobOptions{BufferSize: bufferSize, MaxBuffers: maxBuffers})

	if err != nil {
		l.logger.Printf("[ERROR] Attempt to upload to Azure Blob failed - %s", err)
		return err
	}

	l.logger.Printf("[INFO] Upload of %s to Azure Blob Storage successful", *filename)

	return nil
}

// See Librarian.
func (l *AzureBlobLibrarian) Delete(id SnapshotID) error {
	ctx := context.Background()

	filename := makeConsulKey(l, id)

	blockBlobURL, err := getBlockBlobURL(l.config.AccountName, l.config.AccountKey, l.config.ContainerName, *filename)

	if err != nil {
		return err
	}

	_, err = blockBlobURL.Delete(ctx, azblob.DeleteSnapshotsOptionInclude, azblob.BlobAccessConditions{})

	if err != nil {
		l.logger.Printf("[ERROR] Attempt to delete Azure Blob failed - %s", err)
		return err
	}

	l.logger.Printf("[INFO] Deletion of older snapshot %s in Azure Blob storage successful", *filename)

	return nil
}

// See Librarian.
func (l *AzureBlobLibrarian) List() (SnapshotIDs, error) {
	// Do a fetch call to the bucket for SnapshotIDs

	var ids SnapshotIDs

	ctx := context.Background()

	containerURL, err := getContainerURL(l.config.AccountName, l.config.AccountKey, l.config.ContainerName)

	if err != nil {
		return nil, err
	}

	for marker := (azblob.Marker{}); marker.NotDone(); {
		// Get a result segment starting with the blob indicated by the current Marker.
		listBlob, err := containerURL.ListBlobsFlatSegment(ctx, marker, azblob.ListBlobsSegmentOptions{})

		if err != nil {
			return nil, err
		}

		// ListBlobs returns the start of the next segment; you MUST use this to get
		// the next segment (after processing the current result segment).
		marker = listBlob.NextMarker

		// Process the blobs returned in this result segment (if the segment is empty, the loop body won't execute)
		for _, blobInfo := range listBlob.Segment.BlobItems {
			m := keyRegExp.FindStringSubmatch(blobInfo.Name)
			if m == nil {
				continue
			}

			var id int64
			if id, err = strconv.ParseInt(m[1], 10, 64); err != nil {
				return nil, fmt.Errorf("bad snapshot key %q: %v", blobInfo.Name, err)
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
