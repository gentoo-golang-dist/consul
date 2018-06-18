function build_consul_release {
   GOTAGS="ent" build_consul "$1" "_ent" "$2"
   GOTAGS="ent pro" build_consul "$1" "_pro" "$2"
   GOTAGS="ent prem" build_consul "$1" "_prem" "$2"
}