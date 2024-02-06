kind = "service-splitter"
name = "s3"
namespace = "foo"

splits = [
   {
      weight         = 75
      service_subset = "v1"
   },
   {
      weight = 15
      service_subset = "v2"
   },
   {
      weight = 10
      service = "alt"
      namespace = "foo"
   }
]