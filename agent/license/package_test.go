package license

import (
   "fmt"
   "testing"
   "github.com/stretchr/testify/require"
)

func TestPackage_KnownPackages(t *testing.T) {
   knownPackages := []string{
      "none",
      "premium",
      "pro",
   }
   for _, p := range knownPackages {
      pkg, err := PackageFromString(p)
      require.NoError(t, err)
      require.NotEqual(t, pkg.String(), "unknown")

      if p != "none" {
         require.NotEqual(t, pkg.Features(), FeatureNone)
      } else {
         require.Equal(t, pkg.Features(), FeatureNone)
      }
   }

   _, err := PackageFromString("not-a-package")
   require.Error(t, err)

   invalidPackage := Package(len(knownPackages))
   require.Equal(t, invalidPackage.String(), "unknown")
   require.Equal(t, invalidPackage.Features(), FeatureNone)

   for _, pkg := range AllPackages() {
      pkgStr := pkg.String()
      require.NotEqual(t, "unknown", pkgStr)

      trPkg, err := PackageFromString(pkgStr)
      require.NoError(t, err)
   
      if pkgStr != "none" {
         require.NotEqual(t, PackageNone, trPkg)
      } else {
         fmt.Println("pkgStr:", trPkg)
         require.Equal(t, PackageNone, trPkg)
      }
   }
}