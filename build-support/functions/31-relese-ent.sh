function build_consul_release {
   GOTAGS="ent" build_consul "$1" "ent" "$2"
   GOTAGS="ent pro" build_consul "$1" "pro" "$2"
   GOTAGS="ent prem" build_consul "$1" "prem" "$2"
}