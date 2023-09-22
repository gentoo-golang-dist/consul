# Building Consul Enterprise

In general to build consul enterprise you can just run `make dev` or `make dev-build`. The
main difference between the two is that `make dev` will also refresh all of the tool dependencies
so most of the time you can just run `make dev-build`.

## Use go modules, or hack with GOPATH Magic
Internally the Consul Enterprise source still refers to all packages as just `consul`. This means that when
building the consul-enterprise source code must exists in `${GOPATH}/src/github.com/hashicorp/consul` and not `${GOPATH}/src/github.com/hashicorp/consul-enterprise`. If you also are building OSS Consul as well you may need to temporarily move OSS consul out of your GOPATH and move the enterprise source to its place.

Or, just use go modules and host it outside your GOPATH. The above section is kept for interim time as some tooling is still not great outside GOPATH so some of us choose to keep to our old hacks. You choose!

## Licensing

As of v1.1, Consul Enterprise now requires a license. The default build will produce
a binary that has no license and instead must have one supplied when it starts.

### Building without a built in license

Run:

`make dev-build`

Or:

`GOTAGS='consulent' make dev-build`

### Building with a perpetual premium license

Run:

`GOTAGS='consulent consulprem' make dev-build`

### Building with a perpetual pro license

Run:

`GOTAGS='consulent consulpro' make dev-build`

### Building with additional accepted public keys for signed licenses

By default only the HashiCorp organizations public key is accepted as a valid signer of
license blobs. Using the `dev` build tag we can bake in an additional public key that will
be a valid signer of license blobs.

To build with the extra dev public key included run:

`GOTAGS='consulent consuldev' make dev-build`

The public key that gets built into the binary can be found here: [consul-dev-licenser.pub](agent/licensemanager/consul-dev-licenser.pub)

The corresponding private key is here: [consul-dev-licenser.priv](agent/licensemanager/consul-dev-licenser.priv)

To generate a license for Consul Enterprise, visit the [license.hashicorp.services](https://license.hashicorp.services/)
site. After logging in, type your email address in the "New Customer" field in the top right of the page 
and click the "Create" button. Then look up your email in the table of customers and click it. This will
take you to a new page. On this page click the "New License" button to begin the license creation process.

Your license should be for `Consul v2`. If you have questions, reach out on the 
[`#tech-licensing`](https://app.slack.com/client/T024UT03C/C5M1GHY7P) Slack channel.
Once you are satisfied with your license settings, click "Request" to request the license.
This UI may be visited in the future in order to copy your license. For information on using
the license, refer to the [Consul Licensing Documentation](https://www.consul.io/docs/enterprise/license/overview).

Alternatively, a license may be generated using the [`licenser`](https://github.com/hashicorp/licenser) program. In the general case you can create a Consul license by running:

```
licenser gen -customer=test \
             -flags='{"package":"premium"}' \
             -id=test \
             -install-id="*" \
             -product consul \
             -priv-path <path to your consul-enterprise source>/agent/licensemanager/consul-dev-licenser.priv \
             test.lic
```

## Testing

When running tests you should ensure that a valid Consul Enterprise license is set in your environment. You can set the `CONSUL_LICENSE` env var to the 
signed license itself or store the license in a file and then set the `CONSUL_LICENSE_PATH` env var to point to the license file. With the license in 
your environment all tests should run correctly. Additionally, the envoy integration tests will automatically pick up the license from the environment
and map it through to the containers it creates to allow those tests to run correctly.

Be sure to set the correct tags when running the tests for enterprise as well. 

### Running tests from terminal

```bash
go test ./... -tags="consulent consulprem consuldev"
```

### Running tests in Goland

Select `Run > Edit Configurations`. Then select `Edit Configuration Templates > go test`. 
Then add `-tags="consulent consulprem consuldev"` to `go tool arguments`. Next add `CONSUL_LICENSE=<your license>` or 
`CONSUL_LICENSE_PATH=<your license path>` to the `Environment` field. Hit `Ok` to save the template. 

Now new runtime configurations should use these values by default. 

### Running tests in VS Code

With the go extension installed, go to `File > Settings > Workspace` and search for `go build`. Then update the settings
to include the necessary tags:

```
{
  "go.buildTags": "consulent consulprem consuldev",
}
```

While the environment variables are also inherited from the terminal, you can set them in settings as well:
```
"go.testEnvVars": {
  "CONSUL_LICENSE_PATH": "<path_to_your_license>",
},
```