#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
fixture_pdf="$(mktemp /tmp/estude-g10-smoke-XXXXXX.pdf)"
trap 'rm -f "$fixture_pdf"' EXIT
python3 - "$fixture_pdf" <<'PY'
import sys
stream=b'BT /F1 12 Tf 50 700 Td (G10 bounded PDF source evidence.) Tj ET\n'
objects=[b'<< /Type /Catalog /Pages 2 0 R >>',b'<< /Type /Pages /Kids [3 0 R] /Count 1 >>',b'<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>',b'<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',b'<< /Length '+str(len(stream)).encode()+b' >>\nstream\n'+stream+b'endstream']
pdf=bytearray(b'%PDF-1.4\n');offsets=[0]
for i,obj in enumerate(objects,1):
 offsets.append(len(pdf));pdf.extend(f'{i} 0 obj\n'.encode()+obj+b'\nendobj\n')
xref=len(pdf);pdf.extend(f'xref\n0 {len(offsets)}\n0000000000 65535 f \n'.encode())
for offset in offsets[1:]: pdf.extend(f'{offset:010d} 00000 n \n'.encode())
pdf.extend(f'trailer << /Size {len(offsets)} /Root 1 0 R >>\nstartxref\n{xref}\n%%EOF\n'.encode())
open(sys.argv[1],'wb').write(pdf)
PY
docker run --rm -i --read-only --network none --memory 512m --pids-limit 64 --cap-drop ALL \
 --tmpfs /tmp:rw,noexec,nosuid,size=16m,mode=1777 \
 --entrypoint /bin/sh "${ESTUDE_TEST_IMAGE:-estude-go:local}" -ec '
 test "$(id -u)" = 10001
 cat > /tmp/input.pdf
 prlimit --as=268435456 --cpu=8 --nofile=32 -- pdfinfo /tmp/input.pdf | grep -q "Pages:.*1"
 prlimit --as=268435456 --cpu=8 --nofile=32 -- pdftotext -enc UTF-8 -bbox-layout /tmp/input.pdf /tmp/layout.xhtml
 grep -q "<block " /tmp/layout.xhtml
 grep -q ">evidence.</word>" /tmp/layout.xhtml
' < "$fixture_pdf"
echo 'PASS: bounded PDF extraction in non-root image'
