# Everything Go needs to build and test, and nothing else, so other changes do not rebuild it.
lib:
lib.fileset.toSource {
  root = ./..;
  fileset = lib.fileset.unions [
    ../go.mod
    ../go.sum
    ../cmd
    ../internal
    ../examples
  ];
}
