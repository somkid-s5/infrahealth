# InfraHealth Public Edition

แอป Windows สำหรับตรวจสุขภาพระบบแบบอ่านอย่างเดียว ดูผลตรวจและประวัติได้ในเครื่อง

รองรับการตรวจหน่วยความจำเซิร์ฟเวอร์, Active Directory, Oracle Database, Hardware Management และ Service Checks สำหรับ Host, Filesystem, SFTP และ HTTP

## เริ่มใช้งาน

ติดตั้งบน Windows 10 หรือ 11 แบบ x64 แล้วเพิ่ม Target ของระบบที่ต้องการตรวจ รายละเอียดอยู่ใน [คู่มือรุ่น Windows](docs/release/README.md)

## พัฒนาจากซอร์ส

ติดตั้ง Go ตามรุ่นที่กำหนดใน `go.mod` และติดตั้ง dependencies ด้วย `npm ci --prefix frontend`

ตรวจการทำงานด้วย `go test ./...`, `npm test --prefix frontend` และ `npm run check --prefix frontend`

สร้างชุด Windows ด้วย `build/windows/build-release.ps1` โดยระบุ Go, WebView2 bootstrapper และ NSIS ตามพารามิเตอร์ของสคริปต์ ไฟล์ที่สร้างจะอยู่ใน `dist`

ข้อมูล Target, ผลตรวจ และ Credential ของผู้ใช้ถูกจัดเก็บแยกในเครื่องที่ติดตั้ง
