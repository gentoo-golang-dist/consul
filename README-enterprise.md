# Building Consul Enterprise

In general to build consul enterprise you can just run `make dev` or `make dev-build`. The
main difference between the two is that `make dev` will also refresh all of the tool dependencies
so most of the time you can just run `make dev-build`.

## Use go modules, or hack with GOPATH Magic
Internally the Consul Enterprise source still refers to all packages as just `consul`. This means that when
building the consul-enterprise source code must exists in `${GOPATH}/src/github.com/hashicorp/consul` and not `${GOPATH}/src/github.com/hashicorp/consul-enterprise`. If you also are building OSS Consul as well you may need to temporarily move OSS consul out of your GOPATH and move the enterprise source to its place.

Or, just use go modules and host it outside your GOPATH. The above section is kept for interim time as some tooling is still not great outside GOPATH so some of us choose to keep to our old hacks. You choose!

## Licensing
As of v1.1 Consul Enterprise now requires a license. The default build will produce
a binary that has a temporary premium license but that expires 30 minutes after consul starts.
Alternatively Go build tags can be specified to control what the binary is configured with for
the builtin license.

### Building with a temporary 30m premium license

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

The public key that gets built into the binary can be found here: [consul-dev-licenser.pub](agent/license/consul-dev-licenser.pub)

The corresponding private key is here: [consul-dev-licenser.priv](agent/license/consul-dev-licenser.priv)

In order to generate a license for Consul Enterprise the [`licenser`](https://github.com/hashicorp/licenser) program can be used. In the general case you can create a Consul license by running:

```
licenser gen -customer=test
             -flags='{"package":"premium"}'
             -id=test
             -install-id="*"
             -product consul
             -priv-path <path to your consul-enterprise source>/agent/license/consul-dev-licenser.priv
             test.lic
```

## Testing

When running tests it is best to use `GOTAGS='consulent consulpro'` or `GOTAGS='consulent consulprem'`. There are some snapshot agent tests which will fail if run without either the pro or prem tags.
