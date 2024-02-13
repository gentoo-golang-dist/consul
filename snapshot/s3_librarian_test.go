//go:build consulent

package snapshot

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/aws/aws-sdk-go/service/s3/s3manager"
	"github.com/stretchr/testify/require"
)

type testS3 struct {
	bucket               string
	store                map[string]*bytes.Buffer
	serverSideEncryption string
	encKey               string
}

// Upload implements lites3 interface.
func (s *testS3) Upload(input *s3manager.UploadInput) (*s3manager.UploadOutput, error) {
	if *input.Bucket != s.bucket {
		return nil, fmt.Errorf("bad bucket %q", *input.Bucket)
	}

	var value bytes.Buffer
	if _, err := io.Copy(&value, input.Body); err != nil {
		return nil, err
	}
	s.store[*input.Key] = &value
	if input.ServerSideEncryption != nil {
		s.serverSideEncryption = *input.ServerSideEncryption
	}
	if input.SSEKMSKeyId != nil {
		s.encKey = *input.SSEKMSKeyId
	}
	return nil, nil
}

// DeleteObject implements the lites3 interface.
func (s *testS3) DeleteObject(input *s3.DeleteObjectInput) (*s3.DeleteObjectOutput, error) {
	if *input.Bucket != s.bucket {
		return nil, fmt.Errorf("bad bucket %q", *input.Bucket)
	}

	if _, ok := s.store[*input.Key]; ok {
		delete(s.store, *input.Key)
	} else {
		return nil, fmt.Errorf("object %q not found", *input.Key)
	}
	return nil, nil
}

// ListObjectsPaginated implements the lites3 interface.
func (s *testS3) ListObjectsPaginated(input *s3.ListObjectsInput) ([]*s3.ListObjectsOutput, error) {
	if *input.Bucket != s.bucket {
		return nil, fmt.Errorf("bad bucket %q", *input.Bucket)
	}
	var paginatedResponse []*s3.ListObjectsOutput
	var ret s3.ListObjectsOutput
	ret.IsTruncated = new(bool)
	for key := range s.store {
		if strings.HasPrefix(key, *input.Prefix) {
			var object s3.Object
			object.Key = new(string)
			*object.Key = key
			ret.Contents = append(ret.Contents, &object)
		}
	}
	paginatedResponse = append(paginatedResponse, &ret)
	return paginatedResponse, nil
}

func TestS3Librarian(t *testing.T) {
	dir, err := os.MkdirTemp("", "s3-librarian")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	config := &S3LibrarianConfig{
		Bucket:    "test-bucket",
		KeyPrefix: "test-prefix",
	}

	proxy := &testS3{
		bucket: "test-bucket",
		store:  make(map[string]*bytes.Buffer),
	}

	l := &S3Librarian{
		config: config,
		proxy:  proxy,
	}

	// Create some snapshots.
	var id SnapshotID
	var expected SnapshotIDs
	for id = 0; id < 10; id++ {
		contents := []byte(fmt.Sprintf("[ snap %d ]", id))
		require.NoError(t, createWithByteSlice(l, id, dir, contents))

		buf, ok := proxy.store[*l.makeKey(id)]
		require.Truef(t, ok, "bad: %d", id)

		require.Truef(t, bytes.Equal(contents, buf.Bytes()), "bad: %v vs. %v", contents, buf.Bytes())
		expected = append(expected, id)
	}

	// Make sure the IDs read back correctly.
	ids, err := l.List()
	require.NoError(t, err)

	sort.Sort(ids)
	require.Truef(t, reflect.DeepEqual(ids, expected), "bad: %v vs. %v", ids, expected)

	// Delete the snapshots by rotating them out.
	for id = 0; id < 10; id++ {
		n, err := Rotate(l, 0 /*retain*/, 1 /*limit*/)
		require.NoError(t, err)
		require.Equal(t, 1, n)
	}

	// Make sure there are no more IDs.
	ids, err = l.List()
	require.NoError(t, err)
	require.Empty(t, ids)
}

func TestS3LibrarianWithEncryption(t *testing.T) {
	dir, err := os.MkdirTemp("", "s3-librarian")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	cases := []struct {
		config         S3LibrarianConfig
		expectedEnc    string
		expectedEncKey string
	}{
		{
			S3LibrarianConfig{
				Bucket:               "test-bucket",
				KeyPrefix:            "test-prefix",
				ServerSideEncryption: true,
			},
			"AES256",
			"",
		},
		{
			S3LibrarianConfig{
				Bucket:    "test-bucket",
				KeyPrefix: "test-prefix",
				EnableKMS: true,
			},
			"aws:kms",
			"",
		},
		{
			S3LibrarianConfig{
				Bucket:    "test-bucket",
				KeyPrefix: "test-prefix",
				EnableKMS: true,
				KMSKey:    "mytestkey",
			},
			"aws:kms",
			"mytestkey",
		},
	}

	for _, tc := range cases {
		proxy := &testS3{
			bucket: "test-bucket",
			store:  make(map[string]*bytes.Buffer),
		}

		l := &S3Librarian{
			config: &tc.config,
			proxy:  proxy,
		}

		// Create one snapshot, and  verify that the id is correct, and that the server side encryption header has the right value
		var id SnapshotID = 1111
		var expected SnapshotID = 1111

		contents := []byte(fmt.Sprintf("[ snap %d ]", id))
		require.NoError(t, createWithByteSlice(l, id, dir, contents))

		buf, ok := proxy.store[*l.makeKey(id)]
		require.Truef(t, ok, "bad: %d", id)
		require.Truef(t, bytes.Equal(contents, buf.Bytes()), "bad: %v vs. %v", contents, buf.Bytes())

		// Make sure the ID read back correctly.
		ids, err := l.List()
		require.NoError(t, err)
		require.Len(t, ids, 1)
		require.Equal(t, expected, ids[0])

		// Make sure that the encryption header had the right value
		require.Equal(t, tc.expectedEnc, proxy.serverSideEncryption)

		// Make sure that the encryption key had the right value
		require.Equal(t, tc.expectedEncKey, proxy.encKey)
	}
}

func TestS3LibrarianWithStaticSnapshots(t *testing.T) {
	dir, err := os.MkdirTemp("", "s3-librarian")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	config := &S3LibrarianConfig{
		Bucket:             "test-bucket",
		StaticSnapshotName: "test-snapshot.snap",
	}

	proxy := &testS3{
		bucket: "test-bucket",
		store:  make(map[string]*bytes.Buffer),
	}

	l := &S3Librarian{
		config: config,
		proxy:  proxy,
	}

	// Create one snapshot, and verify that the s3 snapshot is named according to what StaticSnapshotName is set to
	var id SnapshotID = 1111
	expectedName := "test-snapshot.snap"

	contents := []byte(fmt.Sprintf("[ snap %d ]", id))
	if err := createWithByteSlice(l, id, dir, contents); err != nil {
		t.Fatalf("err: %v", err)
	}

	buf, ok := proxy.store[expectedName]
	if !ok {
		t.Fatalf("expected s3 key to be : %v", expectedName)
	}
	if !bytes.Equal(contents, buf.Bytes()) {
		t.Fatalf("bad: %v vs. %v", contents, buf.Bytes())
	}

	// id.List should panic
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("Expect list method to panic when static snapshots are enabled")
		}
	}()
	l.List()
}

func TestAWSConfig(t *testing.T) {
	cases := map[string]struct {
		region          string
		endpoint        string
		accessKeyID     string
		secretAccessKey string
		sessionToken    string
		envVars         map[string]string // no t.Parallel()!
	}{
		"with session token": {
			region:          "test-region-1",
			endpoint:        "test-endpoint-1",
			accessKeyID:     "test-access-key-id-1",
			secretAccessKey: "test-secret-key-1",
			sessionToken:    "test-session-token-1",
		},
		"without session token": {
			region:          "test-region-2",
			endpoint:        "test-endpoint-2",
			accessKeyID:     "test-access-key-id-2",
			secretAccessKey: "test-secret-key-2",
		},
		"accessKeyID from config and AWS_SECRET_ACCESS_KEY from env var": {
			accessKeyID: "test-key-id-1",
			envVars:     map[string]string{"AWS_SECRET_ACCESS_KEY": "test-secret-key-1"},
		},
		"AWS_ACCESS_KEY_ID from env var and secretAccessKey from config": {
			secretAccessKey: "test-secret-key-2",
			envVars:         map[string]string{"AWS_ACCESS_KEY_ID": "test-key-id-2"},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			c := c
			config := &S3LibrarianConfig{
				Region:          c.region,
				Endpoint:        c.endpoint,
				AccessKeyID:     c.accessKeyID,
				SecretAccessKey: c.secretAccessKey,
				SessionToken:    c.sessionToken,
			}
			applyEnvVars(t, c.envVars)

			awsConfig, err := generateAWSConfig(config)
			require.NoError(t, err)
			require.Equal(t, awsConfig.Region, &config.Region)
			require.Equal(t, awsConfig.Endpoint, &config.Endpoint)

			creds, err := awsConfig.Credentials.Get()
			require.NoError(t, err)
			require.Equal(t, config.AccessKeyID, creds.AccessKeyID)
			require.Equal(t, config.SecretAccessKey, creds.SecretAccessKey)
			require.Equal(t, config.SessionToken, creds.SessionToken)
		})
	}
}

// applyEnvVars sets the given environment variables for the duration of the test.
// The environment variables cannot already be set.
func applyEnvVars(t *testing.T, envVars map[string]string) {
	for k, v := range envVars {
		if os.Getenv(k) != "" {
			panic(fmt.Sprintf("env var %q already set to %q", k, v))
		}
		require.NoError(t, os.Setenv(k, v))
	}

	t.Cleanup(func() {
		for k := range envVars {
			require.NoError(t, os.Unsetenv(k))
		}
	})
}
