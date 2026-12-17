{ lib }:
lib.fileset.toSource {
  root = ../.;
  fileset = lib.fileset.unions [
    ../go.mod
    ../go.sum
    ../cmd
    (lib.fileset.fileFilter (file: !(file.hasExt "pyc")) ../core)
    ../third_party
    ../licenses
    ../desktop/CMakeLists.txt
    ../desktop/src
    ../desktop/assets
  ];
}
