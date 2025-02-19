# upgrade-test-generator

`upgrade-test-generator` is used to generate upgrade tests from existing unit tests in Consul.
To generated the upgrade test code, we need two directories of consul: one source version and
the other target version. The generated test code tests upgrading consul from *source* version
to the *target* version.

## Quick start

Checkout a source version of consul, which you want to test upgrading from, e.g., 1.14.x

```bash
git clone --branch release/1.14.x --depth 2 \
      git@github.com:hashicorp/consul-enterprise /path/to/consul-1.14/clone/dir
```

In the current directory of consul, e.g., `main`, run the `upgrade-test-generator` tool to generate the upgrade test code:

```bash
cd test/tools/upgrade-test-generator

# generate upgradde test code for 1.14.x
go run ./cmd/main.go -d /path/to/consul-1.14/clone/dir  -t TestServer -v 1.14.x \
      -o ../../integration/consul-container/test/upgrade

# generate upgradde test code for 1.15.x
go run ./cmd/main.go -d /path/to/consul-1.15/clone/dir  -t TestServer -v 1.15.x \
      -o ../../integration/consul-container/test/upgrade
```

The generated test files are placed at `../../integration/consul-container/test/upgrade/1.14.x` and
 `../../integration/consul-container/test/upgrade/1.15.x`.


_Note_: a helper script [`./generate-upgrade-tests.sh`](../generate-upgrade-tests.sh) is provided for integrating the above steps.

- Examples of running individual test cases:

_Note_: when `-target-version` is omitted, the tests will use the image tagged `consul:local`
_Note_: `GOTAGS=consulent` is required since the tag needs to be passed to unit test of previous version.

```bash
# make sure consul in $PATH is v1.14
cd test/integration/consul-container

# run the generated `TestAPI_HealthChecks_generated` for testing upgrades from 1.14.x to latest:
GOTAGS=consulent TEST_CONSUL_SOURCE_DIR=/path/to/consul-1.14/clone/dir go test \
      -timeout 999s -tags consulent -run ^TestAPI_HealthChecks_generated$ \
      github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/1.14.x/api -v \
      -latest-version 1.14

# run the generated `TestAPI_ACLPolicy_List_generated` for testing upgrades from 1.14.x to latest:
GOTAGS=consulent TEST_CONSUL_SOURCE_DIR=/path/to/consul-1.14/clone/dir go test \
      -timeout 999s -tags consulent -run ^TestAPI_ACLPolicy_List_generated$ \
      github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/1.14.x/api -v \
      -latest-version 1.14

# run the generated `TestAPI_HealthNode_Filter_generated` for testing upgrades from 1.12.3 to 1.13.0:
# note: make sure consul in $PATH is v1.12.3
GOTAGS=consulent TEST_CONSUL_SOURCE_DIR=/path/to/consul-1.14/clone/dir go test \
      -timeout 999s -tags consulent -run ^TestAPI_HealthNode_Filter_generated$ \
      github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/1.12.3/api \
      -latest-version 1.12 -v -target-version 1.13.0
```
