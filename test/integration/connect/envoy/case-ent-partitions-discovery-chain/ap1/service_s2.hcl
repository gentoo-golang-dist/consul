services {
  name = "s2"
  port = 8480
  connect {
    sidecar_service {
      proxy {
        upstreams = [
          {
            destination_name = "s3"
            local_bind_port  = 5003
          }
        ]
      }
    }
  }
  partition = "ap1"
}