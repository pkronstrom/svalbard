Builder scripts that produce artifacts from external data sources.

Naming: <name>-<output-type>.py
  pinkka-sienet-fi-zim.py          — Helsinki Pinkka mushroom course → ZIM
  foraging-habitats-fi-pmtiles.py  — LUKE MS-NFI → Finnish foraging habitat map layer

Each builder is a standalone Python script. They run inside the
svalbard-tools Docker container which provides libzim, ffmpeg, gdal,
tippecanoe, and other dependencies.

A builder can also be a folder, named by a recipe's `build.builder`. The
whole folder is copied to the build workdir as `{builder}` before the first
step. Files and folders whose names start with `.` or `_` are not embedded.
  freesewing-editor/               — FreeSewing pattern editor → app (Node, see its README)
