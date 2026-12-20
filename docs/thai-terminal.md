# การตั้งค่าฟอนต์และ terminal สำหรับภาษาไทยใน TUI

Protonman TUI ทำงานอยู่ใน terminal emulator ตัวจัดการรูปร่างตัวอักษรไทย (shaping การวางสระบน–ล่างและวรรณยุกต์ซ้อน เช่น `น้ำ` `ปู่` `ฎุ`) ฟอนต์ และ line-height จึงเป็นฝั่ง terminal ที่คุม ส่วนโค้ด TUI ดูแลการนับช่องความกว้าง การจัดรูป `ำ` (U+0E33) การตัดบรรทัดไม่ทิ้งสระนำ และการรักษา style ของ Markdown ข้ามบรรทัด

## Terminal และคู่ฟอนต์ที่แนะนำ

- **Terminal:** Ghostty, Kitty, WezTerm หรือ iTerm2 (รองรับ grapheme clustering / DEC mode 2027 และ shaping ไทยได้ดี)
- **คู่ฟอนต์:** ใช้ monospace หลักสำหรับโค้ดคู่กับฟอนต์ไทยแบบ fallback ที่ระยะวรรณยุกต์ไม่ชนกัน เช่น:
  - `JetBrains Mono` หรือ `Cascadia Mono` คู่กับ `Noto Sans Thai Looped`
  - `IBM Plex Mono` คู่กับ `IBM Plex Sans Thai` หรือ `Sarabun`
- ถ้าสระบนหรือวรรณยุกต์ถูกตัดขอบ ลองขยับ line-height ใน terminal เพิ่มขึ้นเล็กน้อย (ประมาณ `1.15`–`1.25`)

## ตัวแปร `PROTONMAN_WIDTH_METHOD`

ค่าเริ่มต้นเป็น `auto` ซึ่งเริ่มจาก `wcwidth` แล้วสลับเป็น `grapheme` เมื่อ terminal ตอบกลับ DEC mode 2027 ถ้าเจอ terminal หรือ `tmux`/SSH ที่นับความกว้าง `สระอำ` (`ำ`) ไม่ตรงกับที่วาดจริงจนกรอบเบี้ยวหรือ cursor เลื่อน ตั้งค่า override ได้เลย:

```bash
PROTONMAN_WIDTH_METHOD=wcwidth protonman    # บังคับ wcwidth (เหมาะกับ Terminal.app / tmux เก่า)
PROTONMAN_WIDTH_METHOD=grapheme protonman   # บังคับ grapheme cluster width
PROTONMAN_WIDTH_METHOD=auto protonman       # ค่าเริ่มต้น ตาม DEC mode 2027
```

## ข้อควรระวังเวลาใช้ผ่าน `tmux` / SSH

- ตรวจสอบว่า `LANG`/`LC_ALL` เป็น UTF-8 (เช่น `en_US.UTF-8` หรือ `th_TH.UTF-8`)
- ถ้าใช้ `tmux` รุ่นเก่าที่ยังไม่ส่งผ่าน mode 2027 ให้ลองตั้ง `PROTONMAN_WIDTH_METHOD=wcwidth` เพื่อกันกรอบขวาและบรรทัดในช่องพิมพ์ไม่ตรงกัน
- ถ้าต้องการลดอาการกะพริบระหว่างพิมพ์หรือ streaming ใช้ร่วมกับ `PROTONMAN_REDUCED_MOTION=1` ได้
