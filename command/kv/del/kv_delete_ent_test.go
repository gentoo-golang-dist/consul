//go:build consulent
// +build consulent

package del

import (
	"bytes"
	"context"
	"strconv"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
)

func TestKVDeleteCommand_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	// Put a key in foo ns
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Namespace: "foo"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Put the same key to the default ns
	pair.Value = []byte("zip")
	_, err = client.KV().Put(pair, nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Verify that key in foo was deleted
	q := api.QueryOptions{Namespace: "foo"}
	pair, _, err = client.KV().Get("foo", &q)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if pair != nil {
		t.Fatalf("bad: %#v", pair)
	}

	// Verify that key in default ns remains
	entry, _, err := client.KV().Get("foo", nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if entry.Key != "foo" {
		t.Fatalf("bad key: %s", entry.Key)
	}
	if entry.Namespace != "default" {
		t.Fatalf("bad ns: %s", entry.Namespace)
	}
	if !bytes.Equal(entry.Value, []byte("zip")) {
		t.Fatalf("bad value: %s", entry.Value)
	}
}

func TestKVDeleteCommand_Recurse_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	keys := []string{"foo/a", "foo/b", "food"}

	// Put some keys in foo ns
	w := api.WriteOptions{Namespace: "foo"}
	for _, k := range keys {
		pair := &api.KVPair{
			Key:   k,
			Value: []byte("bar"),
		}
		_, err := client.KV().Put(pair, &w)
		if err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	// Put same keys in default ns
	for _, k := range keys {
		pair := &api.KVPair{
			Key:   k,
			Value: []byte("zip"),
		}
		_, err := client.KV().Put(pair, nil)
		if err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	// Delete from foo ns
	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-recurse",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Verify that they were deleted from foo
	q := api.QueryOptions{Namespace: "foo"}
	entries, _, err := client.KV().List("", &q)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no entries in foo")
	}

	// Verify that keys in default ns remain
	for _, k := range keys {
		entry, _, err := client.KV().Get(k, nil)
		if err != nil {
			t.Fatalf("err: %#v", err)
		}
		if entry.Key != k {
			t.Fatalf("bad key: %s", entry.Key)
		}
		if entry.Namespace != "default" {
			t.Fatalf("bad ns: %s", entry.Namespace)
		}
		if !bytes.Equal(entry.Value, []byte("zip")) {
			t.Fatalf("bad value: %s", entry.Value)
		}
	}
}

func TestKVDeleteCommand_CAS_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	// Insert key into foo ns
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Namespace: "foo"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Put same key in different ns
	pair.Value = []byte("zip")
	_, err = client.KV().Put(pair, nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Get key's index and attempt cas to different ns with it
	data, _, err := client.KV().Get("foo", nil)
	if err != nil {
		t.Fatal(err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-cas",
		"-modify-index", strconv.FormatUint(data.ModifyIndex, 10),
		"foo",
	}

	code := c.Run(args)
	if code == 0 {
		t.Fatalf("bad: expected error")
	}

	qOpts := api.QueryOptions{Namespace: "foo"}
	data, _, err = client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}

	// Reset buffers
	ui.OutputWriter.Reset()
	ui.ErrorWriter.Reset()

	args = []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-cas",
		"-modify-index", strconv.FormatUint(data.ModifyIndex, 10),
		"foo",
	}

	code = c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Key should be gone from foo
	data, _, err = client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}
	if data != nil {
		t.Fatalf("bad: %#v", data)
	}

	// Verify that key in default ns remains
	entry, _, err := client.KV().Get("foo", nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if entry.Key != "foo" {
		t.Fatalf("bad key: %s", entry.Key)
	}
	if entry.Namespace != "default" {
		t.Fatalf("bad ns: %s", entry.Namespace)
	}
	if !bytes.Equal(entry.Value, []byte("zip")) {
		t.Fatalf("bad value: %s", entry.Value)
	}
}

func TestKVDeleteCommand_Partitioned(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	{
		ap := client.Partitions()

		partition := api.AdminPartition{Name: "foo-part"}
		if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	ui := cli.NewMockUi()
	c := New(ui)

	// Put a key in foo ns
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Partition: "foo-part"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Put the same key to the default ns
	pair.Value = []byte("zip")
	_, err = client.KV().Put(pair, nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Verify that key in foo was deleted
	q := api.QueryOptions{Partition: "foo-part"}
	pair, _, err = client.KV().Get("foo", &q)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if pair != nil {
		t.Fatalf("bad: %#v", pair)
	}

	// Verify that key in default ns remains
	entry, _, err := client.KV().Get("foo", nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if entry.Key != "foo" {
		t.Fatalf("bad key: %s", entry.Key)
	}
	if entry.Namespace != "default" {
		t.Fatalf("bad ns: %s", entry.Namespace)
	}
	if !bytes.Equal(entry.Value, []byte("zip")) {
		t.Fatalf("bad value: %s", entry.Value)
	}
}

func TestKVDeleteCommand_Recurse_Partitioned(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	{
		ap := client.Partitions()

		partition := api.AdminPartition{Name: "foo-part"}
		if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	ui := cli.NewMockUi()
	c := New(ui)

	keys := []string{"foo/a", "foo/b", "food"}

	// Put some keys in foo ns
	w := api.WriteOptions{Partition: "foo-part"}
	for _, k := range keys {
		pair := &api.KVPair{
			Key:   k,
			Value: []byte("bar"),
		}
		_, err := client.KV().Put(pair, &w)
		if err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	// Put same keys in default ns
	for _, k := range keys {
		pair := &api.KVPair{
			Key:   k,
			Value: []byte("zip"),
		}
		_, err := client.KV().Put(pair, nil)
		if err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	// Delete from foo ns
	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-recurse",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Verify that they were deleted from foo
	q := api.QueryOptions{Partition: "foo-part"}
	entries, _, err := client.KV().List("", &q)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no entries in foo")
	}

	// Verify that keys in default ns remain
	for _, k := range keys {
		entry, _, err := client.KV().Get(k, nil)
		if err != nil {
			t.Fatalf("err: %#v", err)
		}
		if entry.Key != k {
			t.Fatalf("bad key: %s", entry.Key)
		}
		if entry.Partition != "default" {
			t.Fatalf("bad partition: %s", entry.Partition)
		}
		if entry.Namespace != "default" {
			t.Fatalf("bad ns: %s", entry.Namespace)
		}
		if !bytes.Equal(entry.Value, []byte("zip")) {
			t.Fatalf("bad value: %s", entry.Value)
		}
	}
}

func TestKVDeleteCommand_CAS_Partitioned(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	{
		ap := client.Partitions()

		partition := api.AdminPartition{Name: "foo-part"}
		if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	ui := cli.NewMockUi()
	c := New(ui)

	// Insert key into foo ns
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Partition: "foo-part"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Put same key in different ns
	pair.Value = []byte("zip")
	_, err = client.KV().Put(pair, nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Get key's index and attempt cas to different ns with it
	data, _, err := client.KV().Get("foo", nil)
	if err != nil {
		t.Fatal(err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-cas",
		"-modify-index", strconv.FormatUint(data.ModifyIndex, 10),
		"foo",
	}

	code := c.Run(args)
	if code == 0 {
		t.Fatalf("bad: expected error")
	}

	qOpts := api.QueryOptions{Partition: "foo-part"}
	data, _, err = client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}

	// Reset buffers
	ui.OutputWriter.Reset()
	ui.ErrorWriter.Reset()

	args = []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-cas",
		"-modify-index", strconv.FormatUint(data.ModifyIndex, 10),
		"foo",
	}

	code = c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Key should be gone from foo
	data, _, err = client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}
	if data != nil {
		t.Fatalf("bad: %#v", data)
	}

	// Verify that key in default ns remains
	entry, _, err := client.KV().Get("foo", nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}
	if entry.Key != "foo" {
		t.Fatalf("bad key: %s", entry.Key)
	}
	if entry.Partition != "default" {
		t.Fatalf("bad partition: %s", entry.Partition)
	}
	if entry.Namespace != "default" {
		t.Fatalf("bad ns: %s", entry.Namespace)
	}
	if !bytes.Equal(entry.Value, []byte("zip")) {
		t.Fatalf("bad value: %s", entry.Value)
	}
}
