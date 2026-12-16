#!/usr/bin/env python3
"""重新生成内置中文字体子集（web/public/fonts/NotoSansSC-subset.woff2）。

为什么需要它：
    部署环境往往没有装任何中文字体，页面里的中文会全部渲染成豆腐块（□□□）。
    项目把 Noto Sans SC 按「实际用到的字符」子集化后随前端一起发布，
    自包含、不依赖目标机器的字体安装。新增中文文案后重新跑一遍本脚本即可补齐字形。

原理：
    扫描 web/ 下的 .js/.css/.html/.json 与 README.md，提取全部汉字 + ASCII + 常用中文标点；
    按每批 280 字调用 Google Fonts 的 text= 子集接口拿到单批 woff2（Google 会拒绝超长 URL，
    所以必须分批）；再用 fontTools 把各批合并成一个 woff2 输出到 public 目录（Vite 原样复制到 dist）。

依赖（仅需装一次，装在当前用户目录即可，不用 sudo）：
    python3 -m pip install --user --break-system-packages fonttools brotli
    # 若系统没有 pip：先 curl -fsSL https://bootstrap.pypa.io/get-pip.py -o /tmp/get-pip.py \
    #     && python3 /tmp/get-pip.py --user --break-system-packages

用法：
    python3 scripts/build_font_subset.py            # 需要联网（访问 fonts.googleapis.com / fonts.gstatic.com）
    python3 scripts/build_font_subset.py --offline  # 各批 woff2 已缓存在临时目录时，跳过联网直接重新合并

输出：
    web/public/fonts/NotoSansSC-subset.woff2  （约 300KB）
生成后无需改 CSS：style.css 里的 @font-face 固定引用这个路径。
"""

import argparse
import glob
import os
import re
import string
import sys
import urllib.parse
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT_DIR = os.path.join(ROOT, "web", "public", "fonts")
OUT_FILE = os.path.join(OUT_DIR, "NotoSansSC-subset.woff2")
CACHE_DIR = "/tmp/openiter_font_chunks"
BATCH = 280
FAMILY = "Noto Sans SC"
UA = {
    "User-Agent": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 "
                  "(KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
}

try:
    from fontTools.ttLib import TTFont
    from fontTools.merge import Merger
except ImportError:
    sys.exit("缺少 fonttools，请先运行：python3 -m pip install --user --break-system-packages fonttools brotli")


def collect_chars():
    """收集项目文案里实际用到的全部字形。"""
    chars = set()
    scan = glob.glob(os.path.join(ROOT, "web", "**", "*"), recursive=True)
    scan += [os.path.join(ROOT, "README.md")]
    for path in scan:
        try:
            if path.endswith((".js", ".css", ".html", ".md", ".json")):
                text = open(path, encoding="utf-8").read()
                chars |= set(re.findall(r"[\u4e00-\u9fff]", text))
        except (OSError, UnicodeDecodeError):
            continue
    # 可见 ASCII 保证中英混排字形一致；中文标点覆盖正文常用符号。
    # 排除 \t\n\r\x0b\x0c 等空白控制符——字体没有它们的字形，校验时应跳过。
    chars |= {c for c in string.printable if not c.isspace()}
    chars |= set("，。！？：；、（）《》“”‘’【】〔〕—…·～￥％")
    return sorted(chars)


def fetch_batch(batch, path):
    """用 text= 接口下载单批已子集化的 woff2，并缓存到 path。"""
    url = (
        f"https://fonts.googleapis.com/css2?family={urllib.parse.quote(FAMILY)}"
        f":wght@400&display=swap&text=" + urllib.parse.quote("".join(batch))
    )
    css = urllib.request.urlopen(
        urllib.request.Request(url, headers=UA), timeout=40
    ).read().decode()
    match = re.search(r"url\((https://[^)]+)\)", css)
    if not match:
        raise RuntimeError("子集 CSS 里没有找到字体 URL")
    data = urllib.request.urlopen(
        urllib.request.Request(match.group(1), headers=UA), timeout=60
    ).read()
    with open(path, "wb") as fh:
        fh.write(data)
    return len(data)


def verify(font_path, chars):
    """校验输出字体确实覆盖全部目标字符。"""
    cmap = TTFont(font_path).getBestCmap()
    missing = [c for c in chars if ord(c) not in cmap]
    if missing:
        print(f"警告：{len(missing)} 个字符未被覆盖：{''.join(missing[:60])}", flush=True)
    return len(missing)


def main():
    ap = argparse.ArgumentParser(description="生成内置中文字体子集")
    ap.add_argument("--offline", action="store_true",
                    help="跳过下载，用 CACHE_DIR 里已有的批次文件直接合并")
    args = ap.parse_args()

    chars = collect_chars()
    print(f"目标字形总数：{len(chars)}", flush=True)
    os.makedirs(OUT_DIR, exist_ok=True)
    os.makedirs(CACHE_DIR, exist_ok=True)

    fonts = []
    for i in range(0, len(chars), BATCH):
        idx = i // BATCH
        batch = chars[i:i + BATCH]
        path = os.path.join(CACHE_DIR, f"chunk_{idx}.woff2")
        if args.offline and not os.path.exists(path):
            sys.exit(f"离线模式缺少缓存批次：{path}，请先联网运行一次")
        if not args.offline and not os.path.exists(path):
            size = fetch_batch(batch, path)
            print(f"批次 {idx}: {len(batch)} 字, {size} bytes", flush=True)
        fonts.append(TTFont(path))

    print("合并字体…", flush=True)
    merged = Merger().merge(fonts)
    merged.flavor = "woff2"
    merged.save(OUT_FILE)

    missing = verify(OUT_FILE, chars)
    size = os.path.getsize(OUT_FILE)
    print(f"输出：{OUT_FILE}（{size} bytes，缺失 {missing} 字）", flush=True)
    if missing:
        sys.exit(1)


if __name__ == "__main__":
    main()
