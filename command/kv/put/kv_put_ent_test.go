//go:build consulent
// +build consulent

package put

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/testrpc"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
)

func TestKVPutCommand_Namespaced(t *testing.T) {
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

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"foo", "bar",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	q := api.QueryOptions{Namespace: "foo"}
	data, _, err := client.KV().Get("foo", &q)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data.Value, []byte("bar")) {
		t.Errorf("bad: %#v", data.Value)
	}
}

func TestKVPutCommand_CAS_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create the initial pair so it has a ModifyIndex.
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Namespace: "foo"}
	if _, err := client.KV().Put(pair, &w); err != nil {
		t.Fatalf("err: %#v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	qOpts := api.QueryOptions{Namespace: "foo"}
	data, _, err := client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-cas",
		"-modify-index", strconv.FormatUint(data.ModifyIndex, 10),
		"foo", "new value",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	data, _, err = client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data.Value, []byte("new value")) {
		t.Errorf("bad: %#v", data.Value)
	}
}

func TestKVPutCommand_AcquireRelease_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	// Create a node and a session
	session := client.Session()
	wOpts := api.WriteOptions{Namespace: "foo"}
	id, _, err := session.Create(&api.SessionEntry{Name: "test", Node: a.Config.NodeName}, &wOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-session", id,
		"-acquire",
		"leader",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	if !strings.Contains(output, "Lock acquired on: leader") {
		t.Fatalf("should have acquired lock: %s", output)
	}

	// Reset buffers
	ui.OutputWriter.Reset()
	ui.ErrorWriter.Reset()

	// Reset flags
	c = New(ui)

	args = []string{
		"-http-addr=" + a.HTTPAddr(),
		"-namespace", "foo",
		"-session", id,
		"-release",
		"leader",
	}

	code = c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output = ui.OutputWriter.String()
	if !strings.Contains(output, "Lock released on: leader") {
		t.Fatalf("should have released lock: %s", output)
	}
}

func TestKVPutCommand_Partitioned(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ap := client.Partitions()

	partition := api.AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"foo", "bar",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	q := api.QueryOptions{Partition: "foo-part"}
	data, _, err := client.KV().Get("foo", &q)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data.Value, []byte("bar")) {
		t.Errorf("bad: %#v", data.Value)
	}

	q = api.QueryOptions{Partition: "default"}
	data, _, err = client.KV().Get("foo", &q)
	if err != nil {
		t.Fatal(err)
	}

	require.Nil(t, data)
}

func TestKVPutCommand_CAS_Partitioned(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ap := client.Partitions()

	partition := api.AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create the initial pair so it has a ModifyIndex.
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Partition: "foo-part"}
	if _, err := client.KV().Put(pair, &w); err != nil {
		t.Fatalf("err: %#v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	qOpts := api.QueryOptions{Partition: "foo-part"}
	data, _, err := client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}
	{
		data, _, err := client.KV().Get("foo", nil)
		if err != nil {
			t.Fatal(err)
		}
		require.Nil(t, data)
	}
	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-cas",
		"-modify-index", strconv.FormatUint(data.ModifyIndex, 10),
		"foo", "new value",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	data, _, err = client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data.Value, []byte("new value")) {
		t.Errorf("bad: %#v", data.Value)
	}
	{
		data, _, err := client.KV().Get("foo", nil)
		if err != nil {
			t.Fatal(err)
		}
		require.Nil(t, data)
	}
}

func TestKVPutCommand_AcquireRelease_Partitioned(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	ap := client.Partitions()
	partition := api.AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	// Create a node and a session
	session := client.Session()
	wOpts := api.WriteOptions{Partition: "foo-part"}
	id, _, err := session.Create(&api.SessionEntry{Name: "test", Node: a.Config.NodeName}, &wOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-session", id,
		"-acquire",
		"leader",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	if !strings.Contains(output, "Lock acquired on: leader") {
		t.Fatalf("should have acquired lock: %s", output)
	}

	// Reset buffers
	ui.OutputWriter.Reset()
	ui.ErrorWriter.Reset()

	// Reset flags
	c = New(ui)

	args = []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition", "foo-part",
		"-session", id,
		"-release",
		"leader",
	}

	code = c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output = ui.OutputWriter.String()
	if !strings.Contains(output, "Lock released on: leader") {
		t.Fatalf("should have released lock: %s", output)
	}
}
