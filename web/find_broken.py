import re
from pathlib import Path

s = Path('work.js').read_text()
lines = s.split('\n')
count = 0
for index, line in enumerate(lines, 1):
    for char in line:
        if char == '`':
            count += 1
    if count % 2 == 1 and index >= 260:
        print(f"odd at line {index}: {line[:100]}")
        break
