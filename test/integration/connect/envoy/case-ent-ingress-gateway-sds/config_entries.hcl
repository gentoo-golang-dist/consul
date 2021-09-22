config_entries {
  bootstrap = [
    {
      kind = "proxy-defaults"
      name = "global"
      config {
        protocol = "http"
      }
    },
    {
      kind = "ingress-gateway"
      name = "ingress-gateway"

      listeners = [
        {
          port     = 9998
          protocol = "http"
          services = [
            {
              name  = "s1"
              namespace = "foo"
              hosts = ["foo.example.com"]
                tls {
                sds {
                  cluster_name = "sds-cluster"
                  cert_resource = "foo.example.com"
                }
              }
            },
            {
              # Route to s2 on a differet domain with different cert
              name  = "s2"
              namespace = "bar"
              hosts = ["www.example.com"]
                tls {
                sds {
                  cluster_name = "sds-cluster"
                  cert_resource = "www.example.com"
                }
              }
            }
          ]
        }
      ]
    }
  ]
}
