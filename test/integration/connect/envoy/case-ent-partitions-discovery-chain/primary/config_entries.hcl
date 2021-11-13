config_entries {
  bootstrap = [
    {
      kind = "proxy-defaults"
      name = "global"
      partition = "default"

      config {
        protocol = "http"
      }
    },
    {
      kind = "proxy-defaults"
      name = "global"
      partition = "ap1"

      config {
        protocol = "http"
      }
    },
    {
      kind      = "service-resolver"
      name      = "s2-ap1"
      partition = "default"

      redirect {
        service   = "s2"
        partition = "ap1"
      }
    },
    {
      kind      = "service-router"
      name      = "s3"
      partition = "default"

      routes = [
        {
          match {
            http {
              path_prefix = "/ap1/"
            }
          }
          destination {
            prefix_rewrite = "/"
            service        = "s3"
            partition      = "ap1"
          }
        }
        # Leave a default catch-all to send unmatched traffic to "default/default/s3"
      ]
    }
  ]
}
