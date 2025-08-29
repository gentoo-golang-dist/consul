kind = "service-router"
name = "s3"
namespace = "foo"

routes = [
   {
      match {
         http {
            header = [
               {
                  name  = "x-redirect-s2"
                  present = true
               },
            ]
         }
      }

      destination {
         service = "s2"
         namespace = "bar"
      }
   }
]