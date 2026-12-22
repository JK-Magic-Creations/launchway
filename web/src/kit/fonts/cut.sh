#!/bin/sh
# Cuts the title font of the web application from Cantarell Extra Bold, as README.md beside it says. It needs uv, which fetches the pinned
# fonttools. usage: cut.sh Cantarell-ExtraBold.otf
set -eu
from="${1:?usage: cut.sh Cantarell-ExtraBold.otf}"
want=908c0fcf954e0557b887a95e9b5bbae7bb92ad72bec54c72c71a4f242e8f72c3
echo "$want  $from" | sha256sum --check --quiet
uvx --from 'fonttools==4.60.1' --with 'brotli==1.1.0' pyftsubset "$from" \
	--unicodes='U+0020-007E,U+00A0-00FF,U+2013,U+2014,U+2018,U+2019,U+201C,U+201D,U+2026' \
	--layout-features='kern,mark,mkmk,ccmp,locl' \
	--name-IDs='0,1,2,3,4,5,6,13,14' \
	--no-hinting --desubroutinize --no-recalc-timestamp --flavor=woff2 \
	--output-file="$(dirname "$0")/cantarell-extrabold.woff2"
sha256sum "$(dirname "$0")/cantarell-extrabold.woff2"
