# Tools

This directory contains tools for various developer utilities such as generating upgrade tests from existing unit tests.
Each tool has its own `README.md` file with more details. There are also top-level scripts for running the tools with
common parameters within the codebase. These scripts are intended to be run from the `./tools` directory. These scripts are described below.

## generate-upgrade-tests.sh

A helper script for invoking the `upgrade-test-generator` tool. The script will invoke the latest version of the code so there is no need to install
the tool ahead of time.

The test generator tool depends on a checkout of a Consul release branch to generate the upgrade tests from, so the script handles the clone and ensuring
that the tool is then run with the correct parameters. An example invocation of the script is:

```bash
./generate-upgrade-tests.sh 1.15.x ../integration/consul-container/test/upgrade

# or use -e to generate code from consul-enterprise
./generate-upgrade-tests.sh -e 1.15.x ../integration/consul-container/test/upgrade
```

This will clone the `1.15.x` branch of Consul into a temporary directory, run the `upgrade-test-generator` tool against it outputting the
generated  upgrade tests into the `../integration/consul-container/test/upgrade` directory which is the convention for where upgrade tests
are stored in the Consul codebase.

Full usage information for the script is available by running `./generate-upgrade-tests.sh -h` and can be seen below:

```bash
Usage: generate-upgrade-tests.sh [--ent] [--help] <version> [<target-dir>]

Options:
  -e, --ent   Generate tests for Consul Enterprise. Consul OSS will be used when this flag is not set. [default: off].
  -h, --help  Prints help.
  
Arguments:
  version      (required) The version of Consul to generate tests. This must map to a release branch in the Consul repository, e.g. 1.10.x or 1.11.x.
  target-dir   (optional) Path to working directory where Consul is checked out. Defaults to current directory when not provided.
```