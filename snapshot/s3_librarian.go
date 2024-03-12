//go:build consulent

package snapshot

import (
	"fmt"
	"os"
	"path"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/aws/aws-sdk-go/service/s3/s3iface"
	"github.com/aws/aws-sdk-go/service/s3/s3manager"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-secure-stdlib/awsutil"
)

// S3LibrarianConfig configures an S3 librarian.
type S3LibrarianConfig struct {
	// AccessKeyID and SecretAccessKey are used to supply authentication
	// information for AWS. SessionToken is needed when using temporary
	// credentials. If these aren't supplied we will also use:
	// - AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY and AWS_SESSION_TOKEN
	// environment variables
	// - A credentials file (~/.aws/credentials) or the file at
	// the path specified by the AWS_SHARED_CREDENTIALS_FILE
	// environment variable
	// - ECS task role metadata (container-specific)
	// - EC2 instance role metadata
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string

	// IAMEndpoint is the AWS IAM endpoint to connect to.
	// Default is to use the global IAM endpoint.
	IAMEndpoint string

	// RoleARN and WebIdentityTokenFile are used to supply authentication
	// information for assuming an IAM role via a federated identity token.
	// RoleSessionName is optional. If these are not provided we will
	// attempt to use:
	// - AWS_ROLE_ARN, AWS_ROLE_SESSION_NAME and AWS_WEB_IDENTITY_TOKEN_FILE
	// environment variables.
	// - A credentials file (~/.aws/credentials) or the file at
	// the path specified by the AWS_SHARED_CREDENTIALS_FILE
	// environment variable
	RoleARN              string
	RoleSessionName      string
	WebIdentityTokenFile string

	// STSEndpoint is the AWS STS endpoint to connect to.
	// Default is to use the global STS endpoint.
	STSEndpoint string

	// Region is the AWS region where the bucket resides.
	Region string

	// Endpoint is the AWS S3 endpoint to connect to.
	Endpoint string

	// Bucket is the S3 bucket to use for snapshots.
	Bucket string

	// KeyPrefix is the path in the bucket to use for snapshots.
	KeyPrefix string

	// StaticSnapshotName is the name of the snapshot. Set this instead of KeyPrefix
	// if you don't want the snapshot agent to version snapshots by timestamp when saving them to s3
	// Note that this will overwrite the filename in s3, to get access to older versions
	// enable bucket versioning http://docs.aws.amazon.com/AmazonS3/latest/dev/UsingBucket.html#bucket-config-options-intro
	StaticSnapshotName string

	// Forces path style ENDPOINT/BUCKET/KEY vs. BUCKET.ENDPOINT/KEY for object creation.  Required by certain S3 compatible storage
	// platforms that don't support virtual bucket addressing
	ForcePathStyle bool

	// When ServerSideEncryption is set, snapshots are saved to S3 with AES-256 encryption
	ServerSideEncryption bool

	// EnableKMS turns on using Amazon KMS for server side encryption instead of the default
	EnableKMS bool

	// When KMSKey is specified, it used as the encryption key. If this is empty and EnableKMS is set, the default KMS key is used.
	// http://docs.aws.amazon.com/AmazonS3/latest/dev/UsingKMSEncryption.html has more information on KMS encryption for S3.
	KMSKey string

	// LastUpdatedBy keeps track of the source of the last update to this config.
	LastUpdatedBy string
}

// S3Librarian stores snapshots in Amazon's S3.
type S3Librarian struct {
	// config is the configuration of the librarian as given at create time.
	config *S3LibrarianConfig

	// proxy connects us to AWS.
	proxy liteS3

	logger hclog.Logger
}

// liteS3 is a tiny version of the S3 interface with just the bits we use here,
// and it abstracts over the fact that we have an uploader and a regular S3 client.
// This allows for much easier mocking for unit tests.
type liteS3 interface {
	Upload(*s3manager.UploadInput) (*s3manager.UploadOutput, error)
	DeleteObject(*s3.DeleteObjectInput) (*s3.DeleteObjectOutput, error)
	ListObjectsPaginated(*s3.ListObjectsInput) ([]*s3.ListObjectsOutput, error)
}

// realS3 adds the s3Lite interface to the real AWS client and uploader.
type realS3 struct {
	// client is an S3 client used to list and delete snapshots.
	client s3iface.S3API

	// uploader is an upload manager used to create new snapshots.
	uploader *s3manager.Uploader
}

// See s3manager.Uploader.
func (s *realS3) Upload(input *s3manager.UploadInput) (*s3manager.UploadOutput, error) {
	return s.uploader.Upload(input)
}

// See s3iface.S3API.
func (s *realS3) DeleteObject(input *s3.DeleteObjectInput) (*s3.DeleteObjectOutput, error) {
	return s.client.DeleteObject(input)
}

// See s3iface.S3API.
func (s *realS3) ListObjectsPaginated(input *s3.ListObjectsInput) ([]*s3.ListObjectsOutput, error) {
	var paginatedResponses []*s3.ListObjectsOutput
	err := s.client.ListObjectsPages(input,
		func(page *s3.ListObjectsOutput, lastPage bool) bool {
			paginatedResponses = append(paginatedResponses, page)
			return !lastPage
		})
	return paginatedResponses, err
}

// NewS3Librarian returns an S3 librarian with the given configuration. See
// S3LibrarianConfig for details on where the AWS authentication information can
// come from.
func NewS3Librarian(config *S3LibrarianConfig, logger hclog.Logger) (*S3Librarian, error) {
	// Make sure they specify both required S3 args, otherwise there will be
	// a confusing low-level error from the AWS client.
	if (config.Region == "") != (config.Bucket == "") {
		return nil, fmt.Errorf("S3 requires region and bucket to both be set, got: region=%q, bucket=%q", config.Region, config.Bucket)
	}

	awsConfig, err := generateAWSConfig(config)
	if err != nil {
		return nil, err
	}

	s, err := session.NewSession(awsConfig)
	if err != nil {
		return nil, err
	}
	client := s3.New(s)
	uploader := s3manager.NewUploaderWithClient(client)
	proxy := &realS3{
		client:   client,
		uploader: uploader,
	}

	return &S3Librarian{
		config: config,
		proxy:  proxy,
		logger: logger.Named("s3-librarian"),
	}, nil
}

// generateAWSConfig returns an aws.Config for the given S3LibrarianConfig
func generateAWSConfig(config *S3LibrarianConfig) (*aws.Config, error) {
	// Preserve the ability to provide static credentials (access key id +
	// secret access key) across both the snapshot agent's config file
	// and environment variables for backwards compatibility.
	//
	// go-secure-stdlib requires both are sourced from the same credentials
	// provider, so we need to handle this ourselves and normalize the config
	// before creating a credsConfig.
	if config.AccessKeyID != "" && config.SecretAccessKey == "" &&
		os.Getenv("AWS_SECRET_ACCESS_KEY") != "" {
		config.SecretAccessKey = os.Getenv("AWS_SECRET_ACCESS_KEY")
	} else if config.AccessKeyID == "" && config.SecretAccessKey != "" &&
		os.Getenv("AWS_ACCESS_KEY_ID") != "" {
		config.AccessKeyID = os.Getenv("AWS_ACCESS_KEY_ID")
	}

	// Maintain compatibility with existing behavior for static credentials.
	// If they are provided in the configuration, use them.
	credsConfig, err := awsutil.NewCredentialsConfig(
		awsutil.WithAccessKey(config.AccessKeyID),
		awsutil.WithSecretKey(config.SecretAccessKey),
		awsutil.WithIamEndpoint(config.IAMEndpoint),
		awsutil.WithStsEndpoint(config.STSEndpoint),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create credentials config: %w", err)
	}

	// Only overwrite the values in the credsConfig if they have been
	// explicitly provided in the snapshot configuration. We don't want
	// to potentially zero-out derived values if none were provided.
	if config.SessionToken != "" {
		credsConfig.SessionToken = config.SessionToken
	}
	if config.RoleARN != "" {
		credsConfig.RoleARN = config.RoleARN
	}
	if config.RoleSessionName != "" {
		credsConfig.RoleSessionName = config.RoleSessionName
	}
	if config.WebIdentityTokenFile != "" {
		credsConfig.WebIdentityTokenFile = config.WebIdentityTokenFile
	}

	creds, err := credsConfig.GenerateCredentialChain()
	if err != nil {
		return nil, fmt.Errorf("failed to generate credential chain: %w", err)
	}
	return &aws.Config{
		Region:           &config.Region,
		Endpoint:         &config.Endpoint,
		S3ForcePathStyle: &config.ForcePathStyle,
		Credentials:      creds,
	}, nil
}

// makeKey returns a key name for the given snapshot ID.
func (l *S3Librarian) makeKey(id SnapshotID) *string {
	base := fmt.Sprintf("consul-%d.snap", id)
	key := path.Join(l.config.KeyPrefix, base)
	return &key
}

var encodingType = "AES256"

// See Librarian.
func (l *S3Librarian) Create(id SnapshotID, snap *os.File) error {
	var encryption *string
	var kmsKey *string

	if l.config.EnableKMS {
		kms := "aws:kms"
		encryption = &kms
		if l.config.KMSKey != "" {
			kmsKey = &l.config.KMSKey
		}
	} else if l.config.ServerSideEncryption {
		aes256 := "AES256"
		encryption = &aes256
	}
	keyToSave := getS3Key(l, id)
	req := &s3manager.UploadInput{
		Bucket:               &l.config.Bucket,
		Key:                  keyToSave,
		Body:                 snap,
		ServerSideEncryption: encryption,
	}

	// TODO(rb): since we now have an io.ReadSeeker instead just an io.Reader
	// we can use (*s3.PutObjectInput).Body instead of
	// (*s3manager.UploadInput).Body which can retry uploads.

	if kmsKey != nil {
		req.SSEKMSKeyId = kmsKey
	}

	if _, err := l.proxy.Upload(req); err != nil {
		return err
	}

	return nil
}
func getS3Key(l *S3Librarian, id SnapshotID) *string {
	if l.config.StaticSnapshotName != "" {
		return &l.config.StaticSnapshotName
	} else {
		return l.makeKey(id)
	}
}

// See Librarian.
func (l *S3Librarian) Delete(id SnapshotID) error {
	req := &s3.DeleteObjectInput{
		Bucket: &l.config.Bucket,
		Key:    getS3Key(l, id),
	}
	if _, err := l.proxy.DeleteObject(req); err != nil {
		return err
	}

	return nil
}

// See Librarian.
func (l *S3Librarian) List() (SnapshotIDs, error) {
	if l.config.StaticSnapshotName != "" {
		//if static snapshots are enabled, we don't versionize them
		panic("List method not supported when static snapshots are enabled")
	}
	req := &s3.ListObjectsInput{
		Bucket: &l.config.Bucket,
		Prefix: &l.config.KeyPrefix,
	}
	paginatedResponse, err := l.proxy.ListObjectsPaginated(req)
	if err != nil {
		return nil, err
	}

	var ids SnapshotIDs
	for _, resp := range paginatedResponse {
		for _, obj := range resp.Contents {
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
	}

	return ids, nil
}

// See Librarian.
func (l *S3Librarian) RotationEnabled() bool {
	return l.config.StaticSnapshotName == ""
}

func (l *S3Librarian) String() string {
	return fmt.Sprintf(
		"Amazon S3 -> Region: %q Bucket: %q Key Prefix: %q Snapshot Name: %q",
		l.config.Region, l.config.Bucket, l.config.KeyPrefix, l.config.StaticSnapshotName,
	)
}
