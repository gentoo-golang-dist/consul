package snapshot

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/aws/aws-sdk-go/service/s3/s3manager"
)

type testS3 struct {
	bucket string
	store  map[string]*bytes.Buffer
}

// See s3manager.Uploader.
func (s *testS3) Upload(input *s3manager.UploadInput) (*s3manager.UploadOutput, error) {
	if *input.Bucket != s.bucket {
		return nil, fmt.Errorf("bad bucket %q", *input.Bucket)
	}

	fmt.Printf("XXX %s\n", *input.Key)
	var value bytes.Buffer
	if _, err := io.Copy(&value, input.Body); err != nil {
		return nil, err
	}
	s.store[*input.Key] = &value
	return nil, nil
}

// See s3iface.S3API.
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

// See s3iface.S3API.
func (s *testS3) ListObjectVersions(input *s3.ListObjectVersionsInput) (*s3.ListObjectVersionsOutput, error) {
	if *input.Bucket != s.bucket {
		return nil, fmt.Errorf("bad bucket %q", *input.Bucket)
	}

	var ret s3.ListObjectVersionsOutput
	ret.IsTruncated = new(bool)
	for key, _ := range s.store {
		if strings.HasPrefix(key, *input.Prefix) {
			var version s3.ObjectVersion
			version.Key = new(string)
			*version.Key = key
			ret.Versions = append(ret.Versions, &version)
		}
	}
	return &ret, nil
}

func TestS3Librarian(t *testing.T) {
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
		if err := l.Create(id, bytes.NewBuffer(contents)); err != nil {
			t.Fatalf("err: %v", err)
		}

		buf, ok := proxy.store[*l.makeKey(id)]
		if !ok {
			t.Fatalf("bad: %d", id)
		}
		if !bytes.Equal(contents, buf.Bytes()) {
			t.Fatalf("bad: %v vs. %v", contents, buf.Bytes())
		}

		expected = append(expected, id)
	}

	// Make sure the IDs read back correctly.
	ids, err := l.List()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	sort.Sort(ids)
	if !reflect.DeepEqual(ids, expected) {
		t.Fatalf("bad: %v vs. %v", ids, expected)
	}

	// Delete the snapshots by rotating them out.
	for id = 0; id < 10; id++ {
		n, err := Rotate(l, 0 /*retain*/, 1 /*limit*/)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if n != 1 {
			t.Fatalf("bad: %d", n)
		}
	}

	// Make sure there are no more IDs.
	ids, err = l.List()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("bad: %v", ids)
	}
}
