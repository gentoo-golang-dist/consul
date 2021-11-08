//go:build consulent
// +build consulent

package get

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
)

func TestKVGetCommand_Namespaced(t *testing.T) {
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

	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}

	w := api.WriteOptions{Namespace: "foo"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Write same key to different ns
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

	// Resulting value should be from key in foo
	output := ui.OutputWriter.String()
	if !strings.Contains(output, "bar") {
		t.Errorf("bad: %#v", output)
	}
}

func TestKVGetCommand_Base64_Namespaced(t *testing.T) {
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

	// Write a key to foo
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Namespace: "foo"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Write same key to different ns
	pair.Value = []byte("zip")
	_, err = client.KV().Put(pair, nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-base64",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad code: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Resulting value should be from key in foo
	output := ui.OutputWriter.String()
	if !strings.Contains(output, base64.StdEncoding.EncodeToString([]byte("bar"))) {
		t.Errorf("bad: %#v", output)
	}
}

func TestKVGetCommand_Detailed_Namespaced(t *testing.T) {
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

	pair := &api.KVPair{
		Key:   "test",
		Value: []byte("bar"),
	}

	w := api.WriteOptions{Namespace: "foo"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-detailed",
		"test",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad code: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	for _, key := range []string{
		"Key              test",
		"Namespace        foo",
		"Value            bar",
	} {
		if !strings.Contains(output, key) {
			t.Fatalf("bad %#v, missing %q", output, key)
		}
	}
}

func TestKVGetCommand_Keys_Namespaced(t *testing.T) {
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

	// Put some keys in foo ns
	keys := []string{"foo/bar", "foo/baz", "foo/zip"}
	for _, key := range keys {
		w := api.WriteOptions{Namespace: "foo"}
		if _, err := client.KV().Put(&api.KVPair{Key: key}, &w); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	// Put some keys with same prefix in default ns
	defaultKeys := []string{"foo/zap", "foo/zop"}
	for _, key := range defaultKeys {
		if _, err := client.KV().Put(&api.KVPair{Key: key}, nil); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-keys",
		"foo/",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad code: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	for _, key := range keys {
		if !strings.Contains(output, key) {
			t.Fatalf("bad %#v missing %q", output, key)
		}
	}

	for _, key := range defaultKeys {
		if strings.Contains(output, key) {
			t.Fatalf("bad %#v unexpected key %q", output, key)
		}
	}
}

func TestKVGetCommand_Recurse_Namespaced(t *testing.T) {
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

	keys := map[string]string{
		"foo/a": "a",
		"foo/b": "b",
		"foo/c": "c",
	}
	for k, v := range keys {
		pair := &api.KVPair{Key: k, Value: []byte(v)}
		if _, err := client.KV().Put(pair, &api.WriteOptions{Namespace: "foo"}); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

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

	output := ui.OutputWriter.String()
	for key, value := range keys {
		if !strings.Contains(output, key+":"+value) {
			t.Fatalf("bad %#v missing %q", output, key)
		}
	}
}

func TestKVGetCommand_RecurseBase64_Namespaced(t *testing.T) {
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

	keys := map[string]string{
		"foo/a": "Hello World 1",
		"foo/b": "Hello World 2",
		"foo/c": "Hello World 3",
	}
	for k, v := range keys {
		pair := &api.KVPair{Key: k, Value: []byte(v)}
		w := api.WriteOptions{Namespace: "foo"}

		if _, err := client.KV().Put(pair, &w); err != nil {
			t.Fatalf("err: %#v", err)
		}

		// Store keys with the same name but different value in default ns
		pair.Value = []byte(fmt.Sprintf("not Hello World"))
		if _, err := client.KV().Put(pair, nil); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-recurse",
		"-base64",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	for key, value := range keys {
		if !strings.Contains(output, key+":"+base64.StdEncoding.EncodeToString([]byte(value))) {
			t.Fatalf("bad %#v missing %q", output, key)
		}
	}
	if strings.Contains(output, base64.StdEncoding.EncodeToString([]byte("not Hello World"))) {
		t.Fatalf("bad %#v got value from key in default ns", output)
	}
}

func TestKVGetCommand_Partitioned(t *testing.T) {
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

	{
		ap := client.Partitions()

		partition := api.AdminPartition{Name: "bar-part"}
		if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	ui := cli.NewMockUi()
	c := New(ui)

	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}

	w := api.WriteOptions{Partition: "foo-part"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Write same key to different ns
	pair.Value = []byte("zip")
	_, err = client.KV().Put(pair, &api.WriteOptions{Partition: "bar-part"})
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

	// Resulting value should be from key in foo
	output := ui.OutputWriter.String()
	if !strings.Contains(output, "bar") {
		t.Errorf("bad: %#v", output)
	}
}

func TestKVGetCommand_Base64_Partitioned(t *testing.T) {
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

	// Write a key to foo
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Partition: "foo-part"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	// Write same key to different ns
	pair.Value = []byte("zip")
	_, err = client.KV().Put(pair, nil)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-base64",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad code: %d. %#v", code, ui.ErrorWriter.String())
	}

	// Resulting value should be from key in foo
	output := ui.OutputWriter.String()
	if !strings.Contains(output, base64.StdEncoding.EncodeToString([]byte("bar"))) {
		t.Errorf("bad: %#v", output)
	}
}

func TestKVGetCommand_Detailed_Partitioned(t *testing.T) {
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

	pair := &api.KVPair{
		Key:   "test",
		Value: []byte("bar"),
	}

	w := api.WriteOptions{Partition: "foo-part"}
	_, err := client.KV().Put(pair, &w)
	if err != nil {
		t.Fatalf("err: %#v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-detailed",
		"test",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad code: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	for _, key := range []string{
		"Key              test",
		"Partition        foo-part",
		"Namespace        default",
		"Value            bar",
	} {
		if !strings.Contains(output, key) {
			t.Fatalf("bad %#v, missing %q", output, key)
		}
	}
}

func TestKVGetCommand_Keys_Partitioned(t *testing.T) {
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

	// Put some keys in foo ns
	keys := []string{"foo/bar", "foo/baz", "foo/zip"}
	for _, key := range keys {
		w := api.WriteOptions{Partition: "foo-part"}
		if _, err := client.KV().Put(&api.KVPair{Key: key}, &w); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	// Put some keys with same prefix in default ns
	defaultKeys := []string{"foo/zap", "foo/zop"}
	for _, key := range defaultKeys {
		if _, err := client.KV().Put(&api.KVPair{Key: key}, nil); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-keys",
		"foo/",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad code: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	for _, key := range keys {
		if !strings.Contains(output, key) {
			t.Fatalf("bad %#v missing %q", output, key)
		}
	}

	for _, key := range defaultKeys {
		if strings.Contains(output, key) {
			t.Fatalf("bad %#v unexpected key %q", output, key)
		}
	}
}

func TestKVGetCommand_Recurse_Partitioned(t *testing.T) {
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

	keys := map[string]string{
		"foo/a": "a",
		"foo/b": "b",
		"foo/c": "c",
	}
	for k, v := range keys {
		pair := &api.KVPair{Key: k, Value: []byte(v)}
		if _, err := client.KV().Put(pair, &api.WriteOptions{Partition: "foo-part"}); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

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

	output := ui.OutputWriter.String()
	for key, value := range keys {
		if !strings.Contains(output, key+":"+value) {
			t.Fatalf("bad %#v missing %q", output, key)
		}
	}
}

func TestKVGetCommand_RecurseBase64_Partitioned(t *testing.T) {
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

	keys := map[string]string{
		"foo/a": "Hello World 1",
		"foo/b": "Hello World 2",
		"foo/c": "Hello World 3",
	}
	for k, v := range keys {
		pair := &api.KVPair{Key: k, Value: []byte(v)}
		w := api.WriteOptions{Partition: "foo-part"}

		if _, err := client.KV().Put(pair, &w); err != nil {
			t.Fatalf("err: %#v", err)
		}

		// Store keys with the same name but different value in default ns
		pair.Value = []byte(fmt.Sprintf("not Hello World"))
		if _, err := client.KV().Put(pair, nil); err != nil {
			t.Fatalf("err: %#v", err)
		}
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-recurse",
		"-base64",
		"foo",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	for key, value := range keys {
		if !strings.Contains(output, key+":"+base64.StdEncoding.EncodeToString([]byte(value))) {
			t.Fatalf("bad %#v missing %q", output, key)
		}
	}
	if strings.Contains(output, base64.StdEncoding.EncodeToString([]byte("not Hello World"))) {
		t.Fatalf("bad %#v got value from key in default ns", output)
	}
}
