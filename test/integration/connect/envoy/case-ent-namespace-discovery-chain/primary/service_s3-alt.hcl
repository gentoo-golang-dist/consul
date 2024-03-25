services {
   id = "s3-alt"
   name = "s3"
   port = 8286
   meta {
      version = "alt"
   }
   connect { 
      sidecar_service {
         port = 9001
      } 
   }
   namespace = "foo"
}