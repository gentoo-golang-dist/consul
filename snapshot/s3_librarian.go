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

type S3LibrarianConfig struct {
	AccessKeyID     string
	SecretAccessKey string
	Region          string
	Bucket          string
	KeyPrefix       string
}

type S3Librarian struct {
	config   *S3LibrarianConfig
	client   *s3.S3
	uploader *s3manager.Uploader
}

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

var keyRegExp = regexp.MustCompile(`^consul-(\d+).snap$`)

func (l *S3Librarian) makeKey(id SnapshotID) *string {
	base := fmt.Sprintf("consul-%d.snap", id)
	key := path.Join(l.config.KeyPrefix, base)
	return &key
}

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

func (l *S3Librarian) List() (SnapshotIDs, error) {
	req := &s3.ListObjectVersionsInput{
		Bucket: &l.config.Bucket,
		Prefix: &l.config.KeyPrefix,
	}
	resp, err := l.client.ListObjectVersions(req)
	if err != nil {
		return nil, err
	}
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
