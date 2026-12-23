# The libraries MyGo lays out text with on Linux. Only the tests of the screens need them.
{
  lib,
  cairo,
  fontconfig,
  freetype,
  glib,
  harfbuzz,
  pango,
}:
lib.makeLibraryPath [
  cairo
  fontconfig
  freetype
  glib
  harfbuzz
  pango
]
