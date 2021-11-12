config_entries {
  bootstrap = [
    {
      kind = "proxy-defaults"
      name = "global"
      partition = "ap1"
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
              partition = "ap1"
              hosts = ["foo.example.com"]
            }
          ]
        }
      ]
    }
  ]
}
