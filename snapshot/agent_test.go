package snapshot

import (
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"os"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testutil"
)

type testLibrarian struct {
	snaps SnapshotIDs
}

func (l *testLibrarian) Create(id SnapshotID, snap io.Reader) error {
	if _, err := io.Copy(ioutil.Discard, snap); err != nil {
		return err
	}
	l.snaps = append(l.snaps, id)
	return nil
}

func (l *testLibrarian) Delete(id SnapshotID) error {
	for i, _ := range l.snaps {
		if l.snaps[i] == id {
			l.snaps = append(l.snaps[:i], l.snaps[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("ID %d not found", id)
}

func (l *testLibrarian) List() (SnapshotIDs, error) {
	return l.snaps, nil
}

func TestAgent(t *testing.T) {
	s := testutil.NewTestServer(t)
	defer s.Stop()

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HttpClient
	client, err := api.NewClient(clientConfig)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	agentConfig := &AgentConfig{
		Service: "consul-snapshot",
	}
	logger := log.New(os.Stderr, "", 0)
	librarian := &testLibrarian{}
	agent, err := NewAgent(agentConfig, logger, client, librarian)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	shutdownCh := make(chan struct{})
	if err := agent.Run(shutdownCh); err != nil {
		t.Fatalf("err: %v", err)
	}
}
