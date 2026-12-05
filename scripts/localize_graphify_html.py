"""Make Graphify's HTML viewer work offline.

Graphify's export loads vis-network from unpkg.com by default. On the first
export, this script downloads the pinned library, verifies its SHA-384 digest,
and saves it under graphify-out/assets/. It rewrites the HTML to load that
local copy. Later exports reuse the verified library.

The graphify-html Make target runs this script after exporting the HTML.
"""

import base64
import hashlib
import re
import sys
from pathlib import Path
from tempfile import NamedTemporaryFile
from urllib.request import urlopen


VIS_URL = "https://unpkg.com/vis-network@9.1.6/standalone/umd/vis-network.min.js"
VIS_SRI = "Ux6phic9PEHJ38YtrijhkzyJ8yQlH8i/+buBR8s3mAZOJrP1gwyvAcIYl3GWtpX1"
VIS_PATH = "assets/vis-network-9.1.6.min.js"
CDN_SCRIPT = re.compile(
    rf'<script src="{re.escape(VIS_URL)}"\s+'
    rf'integrity="sha384-{re.escape(VIS_SRI)}"\s+crossorigin="anonymous"></script>'
)
LOCAL_SCRIPT = f'<script src="{VIS_PATH}"></script>'


def valid_asset(content: bytes) -> bool:
    return base64.b64encode(hashlib.sha384(content).digest()).decode() == VIS_SRI


def write_atomic(path: Path, content: bytes) -> None:
    handle = NamedTemporaryFile(dir=path.parent, delete=False)
    temporary = Path(handle.name)
    try:
        with handle:
            handle.write(content)
        temporary.replace(path)
    finally:
        temporary.unlink(missing_ok=True)


def localize(graph_html: Path) -> None:
    html = graph_html.read_text(encoding="utf-8")
    localized, replacements = CDN_SCRIPT.subn(LOCAL_SCRIPT, html, count=1)
    if not replacements and LOCAL_SCRIPT not in html:
        raise ValueError("Unexpected Graphify HTML template. Check the pinned vis-network version.")

    asset = graph_html.parent / VIS_PATH
    if not asset.is_file() or not valid_asset(asset.read_bytes()):
        with urlopen(VIS_URL, timeout=30) as response:
            content = response.read()
        if not valid_asset(content):
            raise ValueError("Downloaded vis-network failed its SHA-384 integrity check.")
        asset.parent.mkdir(exist_ok=True)
        write_atomic(asset, content)

    if replacements:
        write_atomic(graph_html, localized.encode("utf-8"))
    print(f"Offline HTML ready at {graph_html}")


if __name__ == "__main__":
    try:
        localize(Path(sys.argv[1]))
    except (OSError, ValueError) as exc:
        sys.exit(f"Graphify HTML localization failed: {exc}")
