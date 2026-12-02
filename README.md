<p align="center">
  <img src="docs/images/readme-cover.png" alt="InfraHealth เริ่มเช้าด้วยภาพรวมสุขภาพระบบ" width="100%">
</p>

<h1 align="center">InfraHealth</h1>
<p align="center"><strong>เริ่มเช้าด้วยภาพรวมสุขภาพระบบ</strong><br>แอปสำหรับตรวจสุขภาพระบบแบบอ่านอย่างเดียวบน Windows</p>

<p align="center">
  <img src="https://img.shields.io/badge/Windows-10%20%2F%2011-3076B5?style=flat-square&logo=windows&logoColor=white" alt="Windows 10 และ 11">
  <img src="https://img.shields.io/badge/Platform-x64-4B5563?style=flat-square" alt="แพลตฟอร์ม x64">
  <img src="https://img.shields.io/badge/Public-Preview-79A64A?style=flat-square" alt="รุ่นทดลองสาธารณะ">
</p>

<p align="center">
  <a href="https://somkid-s5.github.io/infrahealth-showcase/"><strong>เว็บไซต์แนะนำแอป</strong></a> &nbsp; · &nbsp;
  <a href="https://somkid-s5.github.io/infrahealth-showcase/#demo"><strong>ทดลองใช้งาน</strong></a> &nbsp; · &nbsp;
  <a href="https://github.com/somkid-s5/infrahealth/releases/tag/v1.1.4-preview"><strong>ดาวน์โหลด</strong></a> &nbsp; · &nbsp;
  <a href="https://somkid-s5.github.io/infrahealth-showcase/docs/quick-start.html"><strong>คู่มือเริ่มต้น</strong></a>
</p>

---

เมื่อเริ่มงานแต่ละวัน InfraHealth ช่วยรวมผลตรวจจากหลายระบบไว้ในหน้าจอเดียว เพิ่มเป้าหมายของคุณ สั่งตรวจ แล้วดูว่าอะไรปกติและเรื่องไหนควรติดตาม พร้อมเปิดประวัติหรือส่งออกรายงานได้ในแอป

<p align="center">
  <img src="docs/images/dashboard.webp" alt="หน้าภาพรวม InfraHealth แสดงสถานะและผลตรวจจากข้อมูลสมมติ" width="100%">
  <br><sub>หน้าภาพรวมแสดงผลจากข้อมูลสมมติ</sub>
</p>

## Features — สิ่งที่ตรวจได้

| ชุดตรวจ | ตัวอย่างข้อมูลที่ดูได้ |
|:---|:---|
| **หน่วยความจำเซิร์ฟเวอร์** | การใช้และหน่วยความจำที่พร้อมใช้บน Windows และ Linux |
| **Active Directory** | การเข้าถึง Domain Controller, บริการ, การจำลองข้อมูล, DNS และเวลา |
| **Oracle Database** | Listener, ฐานข้อมูล, พื้นที่จัดเก็บ และระบบไฟล์เมื่อเปิดใช้ |
| **ฮาร์ดแวร์** | สถานะตัวควบคุมและชิ้นส่วนที่อุปกรณ์รายงาน |
| **Service Checks** | เครื่องและระบบไฟล์ผ่าน SSH, การรับไฟล์ผ่าน SFTP และ HTTP API |

ผลที่แสดงขึ้นอยู่กับการตั้งค่า สิทธิ์บัญชี และข้อมูลที่ระบบปลายทางเปิดให้ตรวจ

## Product screenshots — ดูแอปก่อนติดตั้ง

| ภาพรวม | ระบบ | ประวัติ |
|:---:|:---:|:---:|
| ![หน้าภาพรวม](docs/images/dashboard.webp) | ![หน้าระบบ](docs/images/systems.webp) | ![หน้าประวัติ](docs/images/history.webp) |
| ดูสถานะรวมและประเด็นที่ต้องติดตาม | ดูผลแยกตามเป้าหมาย | เปิดผลการตรวจย้อนหลัง |

[ทดลองตรวจข้อมูลสมมติบนเว็บ](https://somkid-s5.github.io/infrahealth-showcase/#demo) · [ชมวิดีโอสาธิต 52 วินาที](https://somkid-s5.github.io/infrahealth-showcase/media/walkthrough.mp4)

> ภาพ วิดีโอ และการทดลองบนเว็บใช้ข้อมูลสมมติ แอปที่ติดตั้งเริ่มต้นด้วยการตั้งค่าเปล่า

## เริ่มใช้งาน

1. ดาวน์โหลด [InfraHealth Public Preview สำหรับ Windows](https://github.com/somkid-s5/infrahealth/releases/tag/v1.1.4-preview) และตรวจสอบ SHA-256 ที่เผยแพร่คู่กับไฟล์
2. เปิดตัวติดตั้งบน **Windows 10 หรือ 11 แบบ x64** แล้วเปิด InfraHealth Public Edition
3. ไปที่ **ตั้งค่า → เพิ่ม Target** เลือกชุดตรวจและกรอกข้อมูลปลายทาง หากต้องใช้บัญชีให้เพิ่มโปรไฟล์ Credential ที่มีสิทธิ์เหมาะสม
4. ทดสอบการเชื่อมต่อ จากนั้นกด **ตรวจเลย** หรือสั่งตรวจเป้าหมายทั้งหมดจากหน้าภาพรวม สำหรับ SSH และ SFTP ให้ตรวจสอบลายนิ้วมือของโฮสต์ก่อนยืนยัน

[อ่านคู่มือติดตั้งและตั้งค่าโดยละเอียด →](https://somkid-s5.github.io/infrahealth-showcase/docs/quick-start.html)

> **สถานะรุ่นทดลอง:** ตัวติดตั้งยังไม่มีลายเซ็นดิจิทัลและยังไม่ได้ทดสอบติดตั้งบน Windows เครื่องใหม่ Windows อาจแสดงคำเตือนผู้เผยแพร่ไม่รู้จัก

## Data and safety — ข้อมูลและการตั้งค่า

- แอปรุ่นสาธารณะเก็บการตั้งค่าและประวัติแยกไว้ในเครื่องของผู้ใช้
- เพิ่มระบบและบัญชีของคุณเอง ไม่ต้องใช้ข้อมูลตั้งต้นจากองค์กรใด
- การตรวจใช้สิทธิ์ของบัญชีที่คุณกำหนด จึงควรเลือกบัญชีแบบอ่านอย่างเดียวตามความเหมาะสม

## Local development — สำหรับผู้พัฒนา

ซอร์สแอปใช้ Go และ Svelte เริ่มจากติดตั้ง Go ตามรุ่นที่ระบุใน `go.mod` และ Node.js แล้วติดตั้ง dependencies ของส่วนหน้าจอ

```powershell
npm ci --prefix frontend
go test ./...
npm test --prefix frontend
npm run check --prefix frontend
```

สร้างชุด Windows ด้วย `build/windows/build-release.ps1` โดยเตรียม Go, WebView2 Bootstrapper และ NSIS ตามพารามิเตอร์ของสคริปต์ ดูรายละเอียดเพิ่มเติมใน [คู่มือรุ่น Windows](docs/release/README.md)

---

## English overview

**InfraHealth** is a read-only Windows desktop operations workspace (`Go + Wails v2 + Svelte + SQLite`) designed for daily infrastructure health rounds.

- **Scope & Safety:** Read-only checks across server memory (Windows/Linux via SSH), Active Directory (DC reachability, services, replication, DNS/time), Oracle Database (listener, instance, tablespace/OS storage), hardware controllers, and service checks (SSH, SFTP, HTTP API).
- **Tech stack & architecture:** Native Go backend (`internal/checker`, `internal/coordinator`, `internal/runner`, `internal/persistence`) embedded with a Svelte frontend via Wails v2, persisting encrypted target credentials and check history in local SQLite (`modernc.org/sqlite`).
- **Verification & Demo:** [Interactive Browser Demo](https://somkid-s5.github.io/infrahealth-showcase/#demo) · [52s Walkthrough Video](https://somkid-s5.github.io/infrahealth-showcase/media/walkthrough.mp4) · [v1.1.4-preview Windows Release](https://github.com/somkid-s5/infrahealth/releases/tag/v1.1.4-preview).

---

<p align="center">สร้างมาเพื่อให้เริ่มวันทำงานด้วยภาพรวมที่ชัดเจนขึ้น 🌿</p>
