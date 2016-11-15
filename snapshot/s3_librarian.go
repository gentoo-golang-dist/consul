package snapshot

import (
	"fmt"
	"io"
	"path"
	"regexp"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/defaults"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/aws/aws-sdk-go/service/s3/s3manager"
)

// S3LibrarianConfig configures an S3 librarian.
type S3LibrarianConfig struct {
	// AccessKeyID and SecretAccessKey are used to supply authentication
	// information for AWS. If these aren't supplied we will also use:
	// - AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY environment
	// variables
	// - A credentials file (~/.aws/credentials) or the file at
	// the path specified by the AWS_SHARED_CREDENTIALS_FILE
	// environment variable
	// - ECS task role metadata (container-specific)
	// - EC2 instance role metadata
	AccessKeyID     string
	SecretAccessKey string

	// Region is the AWS region where the bucket resides.
	Region string

	// Bucket is the S3 bucket to use for snapshots.
	Bucket string

	// KeyPrefix is the path in the bucket to use for snapshots.
	KeyPrefix string
}

// S3Librarian stores snapshots in Amazon's S3.
type S3Librarian struct {
	// config is the configuration of the librarian as given at create time.
	config *S3LibrarianConfig

	// client is an S3 client used to list and delete snapshots.
	client *s3.S3

	// uploader is an upload manager used to create new snapshots.
	uploader *s3manager.Uploader
}

// NewS3Librarian returns an S3 librarian with the given configuration. See
// S3LibrarianConfig for details on where the AWS authentication information can
// come from.
func NewS3Librarian(config *S3LibrarianConfig) (*S3Librarian, error) {
	awsConfig := &aws.Config{
		Region: &config.Region,
		Credentials: credentials.NewChainCredentials(
			[]credentials.Provider{
				&credentials.StaticProvider{
					Value: credentials.Value{
						AccessKeyID:     config.AccessKeyID,
						SecretAccessKey: config.SecretAccessKey,
					},
				},
				&credentials.EnvProvider{},
				&credentials.SharedCredentialsProvider{},
				defaults.RemoteCredProvider(*(defaults.Config()), defaults.Handlers()),
			}),
	}

	s, err := session.NewSession(awsConfig)
	if err != nil {
		return nil, err
	}

	return &S3Librarian{
		config:   config,
		client:   s3.New(s),
		uploader: s3manager.NewUploader(s),
	}, nil
}

// keyRegExp lets us filter S3's contents for snapshots.
var keyRegExp = regexp.MustCompile(`^consul-(\d+).snap$`)

// makeKey returns a key name for the given snapshot ID.
func (l *S3Librarian) makeKey(id SnapshotID) *string {
	base := fmt.Sprintf("consul-%d.snap", id)
	key := path.Join(l.config.KeyPrefix, base)
	return &key
}

// See Librarian.
func (l *S3Librarian) Create(id SnapshotID, snap io.Reader) error {
	req := &s3manager.UploadInput{
		Bucket: &l.config.Bucket,
		Key:    l.makeKey(id),
		Body:   snap,
	}
	if _, err := l.uploader.Upload(req); err != nil {
		return err
	}

	return nil
}

// See Librarian.
func (l *S3Librarian) Delete(id SnapshotID) error {
	req := &s3.DeleteObjectInput{
		Bucket: &l.config.Bucket,
		Key:    l.makeKey(id),
	}
	if _, err := l.client.DeleteObject(req); err != nil {
		return err
	}

	return nil
}

// See Librarian.
func (l *S3Librarian) List() (SnapshotIDs, error) {
	req := &s3.ListObjectVersionsInput{
		Bucket: &l.config.Bucket,
		Prefix: &l.config.KeyPrefix,
	}
	resp, err := l.client.ListObjectVersions(req)
	if err != nil {
		return nil, err
	}

	// We don't expect to have a huge number of objects, especially with our
	// prefix filter, so we don't deal with the complexity of pagination.
	// This will at least let us know if we need it without getting confused
	// and eating snapshots.
	if *resp.IsTruncated {
		return nil, fmt.Errorf("truncated S3 responses not supported")
	}

	var ids SnapshotIDs
	for _, obj := range resp.Versions {
		m := keyRegExp.FindStringSubmatch(path.Base(*obj.Key))
		if m == nil {
			continue
		}

		var id int64
		if _, err := fmt.Sscanf(m[1], "%d", &id); err != nil {
			return nil, fmt.Errorf("bad snapshot key %q: %v", *obj.Key, err)
		}
		ids = append(ids, SnapshotID(id))
	}

	return ids, nil
}
