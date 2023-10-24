services {
  name = "s2"
  port = 8180
  connect {
    sidecar_service {
      proxy {
        upstreams = [
          {
            destination_name = "s1"
            local_bind_port  = 5002
          },
          {
            destination_name = "s1-ap1"
            local_bind_port  = 5003
          },
        ]
      }
    }
  }
}