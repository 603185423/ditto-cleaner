"""Generate a sample Ditto.db for screenshots and testing."""

import os
import random
import sqlite3
import struct
import time
import zlib

SAMPLE_DB = os.path.join(os.path.dirname(__file__), "..", "sample", "Ditto.db")

# Sample text content
TEXTS = [
    "Hello, World!",
    "SELECT * FROM users WHERE id = 1;",
    "https://github.com/ditto-cp/ditto",
    "Lorem ipsum dolor sit amet, consectetur adipiscing elit.",
    "func main() { fmt.Println(\"Hello\") }",
    "npm install --save-dev typescript",
    "docker run -d -p 8080:80 nginx",
    "git commit -m 'fix: resolve clipboard issue'",
    "192.168.1.1",
    "const result = await fetch('/api/data');",
    "ERROR: connection refused to host: localhost:5432",
    "2024-03-15 14:30:00 [INFO] Server started on port 8080",
    "C:\\Users\\demo\\Documents\\report.pdf",
    "export PATH=$PATH:/usr/local/go/bin",
    "{\"name\": \"Ditto\", \"version\": \"3.24.214.0\"}",
    "pip install requests beautifulsoup4",
    "kubectl get pods -n production",
    "ALTER TABLE clips ADD COLUMN category VARCHAR(50);",
    "ssh -i ~/.ssh/id_rsa user@server.example.com",
    "The quick brown fox jumps over the lazy dog.",
    "你好世界！这是一段中文剪贴板内容。",
    "会议纪要：2024年Q1产品规划讨论",
    "收件人：张三 主题：项目进度更新",
    "密码已重置，新密码已发送至您的邮箱。",
    "感谢您的购买！订单号：2024031500123",
]

HTML_SAMPLES = [
    "<h1>Welcome to Ditto</h1><p>A clipboard manager for Windows.</p>",
    "<table><tr><th>Name</th><th>Value</th></tr><tr><td>Version</td><td>3.24</td></tr></table>",
    '<div style="color:blue;font-size:16px">Styled content from web page</div>',
    "<ul><li>Item 1</li><li>Item 2</li><li>Item 3</li></ul>",
    '<a href="https://example.com">Link text</a> with <strong>bold</strong> and <em>italic</em>',
    "<pre><code>console.log('Hello');</code></pre>",
]

RTF_SAMPLE = r"{\rtf1\ansi\deff0{\colortbl;\red0\green0\blue0;\red255\green0\blue0;}Hello \cf2 World\cf1!}"

FILE_PATHS = [
    r"C:\Users\demo\Documents\report.docx",
    r"C:\Users\demo\Pictures\screenshot.png",
    r"C:\Users\demo\Downloads\installer.exe",
    r"D:\Projects\ditto-cleaner\main.go",
]


def make_cf_html(html_body):
    """Create CF_HTML format with header."""
    frag = f"<!--StartFragment-->{html_body}<!--EndFragment-->"
    header_tmpl = (
        "Version:0.9\r\n"
        "StartHTML:{sh:010d}\r\n"
        "EndHTML:{eh:010d}\r\n"
        "StartFragment:{sf:010d}\r\n"
        "EndFragment:{ef:010d}\r\n"
    )
    prefix = "<html><body>\r\n"
    suffix = "\r\n</body></html>"
    # Calculate with placeholder lengths
    h = header_tmpl.format(sh=0, eh=0, sf=0, ef=0)
    sh = len(h)
    sf = sh + len(prefix)
    ef = sf + len(frag)
    eh = ef + len(suffix)
    header = header_tmpl.format(sh=sh, eh=eh, sf=sf, ef=ef)
    return (header + prefix + frag + suffix).encode("utf-8")


def make_dib(width, height):
    """Create a simple CF_DIB (BMP without file header) with random colored blocks."""
    bpp = 24
    row_size = (width * 3 + 3) & ~3
    bi_header = struct.pack(
        "<IiiHHIIiiII",
        40, width, height, 1, bpp, 0, row_size * height, 2835, 2835, 0, 0,
    )
    pixels = bytearray()
    colors = [
        (66, 135, 245),   # blue
        (52, 211, 153),   # green
        (251, 146, 60),   # orange
        (167, 139, 250),  # purple
        (244, 114, 182),  # pink
        (148, 163, 184),  # gray
    ]
    block_h = max(1, height // 4)
    block_w = max(1, width // 4)
    for y in range(height):
        row = bytearray()
        for x in range(width):
            ci = ((y // block_h) * 4 + (x // block_w)) % len(colors)
            b, g, r = colors[ci]
            # Add some noise
            r = max(0, min(255, r + random.randint(-20, 20)))
            g = max(0, min(255, g + random.randint(-20, 20)))
            b = max(0, min(255, b + random.randint(-20, 20)))
            row += bytes([b, g, r])
        # Pad to 4-byte boundary
        while len(row) % 4 != 0:
            row += b"\x00"
        pixels += row
    return bi_header + bytes(pixels)


def make_hdrop(paths):
    """Create CF_HDROP data."""
    offset = 20
    is_wide = 1
    header = struct.pack("<IIIII", offset, 0, 0, 0, is_wide)
    path_data = "\0".join(paths) + "\0\0"
    return header + path_data.encode("utf-16-le")


def main():
    os.makedirs(os.path.dirname(SAMPLE_DB), exist_ok=True)
    if os.path.exists(SAMPLE_DB):
        os.remove(SAMPLE_DB)

    conn = sqlite3.connect(SAMPLE_DB)
    cur = conn.cursor()

    # Create Ditto schema
    cur.execute("""CREATE TABLE Main(
        lID INTEGER PRIMARY KEY AUTOINCREMENT,
        lDate INTEGER, mText TEXT, lShortCut INTEGER, lDontAutoDelete INTEGER,
        CRC INTEGER, bIsGroup INTEGER, lParentID INTEGER, QuickPasteText TEXT,
        clipOrder REAL, clipGroupOrder REAL, globalShortCut INTEGER,
        lastPasteDate INTEGER, stickyClipOrder REAL, stickyClipGroupOrder REAL,
        MoveToGroupShortCut INTEGER, GlobalMoveToGroupShortCut INTEGER
    )""")
    cur.execute("""CREATE TABLE Data(
        lID INTEGER PRIMARY KEY AUTOINCREMENT,
        lParentID INTEGER, strClipBoardFormat TEXT, ooData BLOB
    )""")
    cur.execute("""CREATE TABLE Types(
        lID INTEGER PRIMARY KEY AUTOINCREMENT, TypeText TEXT
    )""")
    cur.execute("""CREATE TABLE CopyBuffers(
        lID INTEGER PRIMARY KEY, lClipID INTEGER, lCopyBuffer INTEGER
    )""")
    cur.execute("""CREATE TABLE MainDeletes(
        lID INTEGER, deleteDate TEXT
    )""")

    # Create indexes
    cur.execute("CREATE INDEX Main_CRC ON Main(CRC ASC)")
    cur.execute("CREATE INDEX Data_ParentId_Format ON Data(lParentID COLLATE BINARY ASC, strClipBoardFormat COLLATE NOCASE ASC)")

    random.seed(42)
    now = int(time.time())
    clip_id = 0

    # Generate clips spread over 6 months
    for i in range(500):
        clip_id += 1
        days_ago = random.randint(0, 180)
        ts = now - days_ago * 86400 - random.randint(0, 86400)
        crc = zlib.crc32(f"clip_{i}".encode()) & 0xFFFFFFFF

        # Decide clip type
        roll = random.random()
        if roll < 0.45:
            # Plain text
            text = random.choice(TEXTS)
            if random.random() < 0.3:
                text = text * random.randint(2, 10)  # longer text
            cur.execute(
                "INSERT INTO Main(lDate,mText,lShortCut,lDontAutoDelete,CRC,bIsGroup,lParentID,clipOrder,clipGroupOrder,globalShortCut,lastPasteDate,stickyClipOrder,stickyClipGroupOrder,MoveToGroupShortCut,GlobalMoveToGroupShortCut) VALUES(?,?,0,0,?,0,0,?,0,0,0,0,0,0,0)",
                (ts, text, crc, float(clip_id)),
            )
            text_bytes = text.encode("utf-16-le") + b"\x00\x00"
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'CF_UNICODETEXT',?)", (clip_id, text_bytes))
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'CF_TEXT',?)", (clip_id, text.encode("utf-8") + b"\x00"))

        elif roll < 0.65:
            # HTML
            html_body = random.choice(HTML_SAMPLES)
            text = html_body[:100]
            cur.execute(
                "INSERT INTO Main(lDate,mText,lShortCut,lDontAutoDelete,CRC,bIsGroup,lParentID,clipOrder,clipGroupOrder,globalShortCut,lastPasteDate,stickyClipOrder,stickyClipGroupOrder,MoveToGroupShortCut,GlobalMoveToGroupShortCut) VALUES(?,?,0,0,?,0,0,?,0,0,0,0,0,0,0)",
                (ts, text, crc, float(clip_id)),
            )
            cf_html = make_cf_html(html_body)
            text_bytes = text.encode("utf-16-le") + b"\x00\x00"
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'CF_UNICODETEXT',?)", (clip_id, text_bytes))
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'CF_TEXT',?)", (clip_id, text.encode("utf-8") + b"\x00"))
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'HTML Format',?)", (clip_id, cf_html))

        elif roll < 0.85:
            # Image
            w = random.choice([64, 128, 256, 320, 640])
            h = random.choice([48, 96, 128, 240, 480])
            dib = make_dib(w, h)
            text = f"Copied Image - {w}x{h}"
            cur.execute(
                "INSERT INTO Main(lDate,mText,lShortCut,lDontAutoDelete,CRC,bIsGroup,lParentID,clipOrder,clipGroupOrder,globalShortCut,lastPasteDate,stickyClipOrder,stickyClipGroupOrder,MoveToGroupShortCut,GlobalMoveToGroupShortCut) VALUES(?,?,0,0,?,0,0,?,0,0,0,0,0,0,0)",
                (ts, text, crc, float(clip_id)),
            )
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'CF_DIB',?)", (clip_id, dib))

        elif roll < 0.93:
            # RTF
            text = "Hello World!"
            cur.execute(
                "INSERT INTO Main(lDate,mText,lShortCut,lDontAutoDelete,CRC,bIsGroup,lParentID,clipOrder,clipGroupOrder,globalShortCut,lastPasteDate,stickyClipOrder,stickyClipGroupOrder,MoveToGroupShortCut,GlobalMoveToGroupShortCut) VALUES(?,?,0,0,?,0,0,?,0,0,0,0,0,0,0)",
                (ts, text, crc, float(clip_id)),
            )
            text_bytes = text.encode("utf-16-le") + b"\x00\x00"
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'CF_UNICODETEXT',?)", (clip_id, text_bytes))
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'Rich Text Format',?)", (clip_id, RTF_SAMPLE.encode("utf-8")))

        else:
            # File drop
            paths = random.sample(FILE_PATHS, random.randint(1, 3))
            text = "Copied File - " + paths[0]
            cur.execute(
                "INSERT INTO Main(lDate,mText,lShortCut,lDontAutoDelete,CRC,bIsGroup,lParentID,clipOrder,clipGroupOrder,globalShortCut,lastPasteDate,stickyClipOrder,stickyClipGroupOrder,MoveToGroupShortCut,GlobalMoveToGroupShortCut) VALUES(?,?,0,0,?,0,0,?,0,0,0,0,0,0,0)",
                (ts, text, crc, float(clip_id)),
            )
            hdrop = make_hdrop(paths)
            cur.execute("INSERT INTO Data(lParentID,strClipBoardFormat,ooData) VALUES(?,'CF_HDROP',?)", (clip_id, hdrop))

    conn.commit()
    conn.close()

    size = os.path.getsize(SAMPLE_DB)
    print(f"Generated {SAMPLE_DB}")
    print(f"  Clips: {clip_id}")
    print(f"  Size: {size / 1024:.1f} KB")


if __name__ == "__main__":
    main()
