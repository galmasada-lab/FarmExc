#!/usr/bin/env bash
# One-click render for the FarmExc promo video. Run from anywhere.
#   ./render.sh                # Hebrew  -> output/farmexc-promo-he.mp4
#   ./render.sh --lang en      # English -> output/farmexc-promo-en.mp4
#   ./render.sh --lang all     # both
# More options: ./render.sh --help
set -euo pipefail
cd "$(dirname "$0")"
command -v ffmpeg >/dev/null || { echo "ffmpeg is required (apt install ffmpeg / brew install ffmpeg)"; exit 1; }
python3 -c "import PIL" 2>/dev/null || { echo "Pillow is required: pip install -r engine/requirements.txt"; exit 1; }
exec python3 engine/render.py "$@"
