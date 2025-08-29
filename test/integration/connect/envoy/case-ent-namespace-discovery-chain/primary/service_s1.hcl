services {
   name = "s1"
   port = 8000
   connect {
      sidecar_service {
         port = 9000
         proxy { 
            upstreams = [
               {
                  destination_name = "s3"
                  destination_namespace = "foo"
                  local_bind_port = 5000
                  mesh_gateway {
                     mode = "local"
                  }
               }
            ]
         }
      }
   }  
}