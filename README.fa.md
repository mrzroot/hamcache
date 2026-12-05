<p align="center"><a href="https://mrzroot.github.io/hamcache/"><picture><source media="(prefers-color-scheme: dark)" srcset=".github/assets/mrz-banner-dark.svg"><img src=".github/assets/mrz-banner-light.svg" alt="هم‌کش (HAMCACHE) — یک‌بار دانلود کنید. همه‌جا بسازید." width="100%"></picture></a></p>

<p align="center">
  <a href="LICENSE"><img alt="مجوز Apache-2.0" src="https://img.shields.io/github/license/mrzroot/hamcache?style=flat-square"></a>
  <img alt="Go و SQLite" src="https://img.shields.io/badge/Go-SQLite%20%2B%20SHA--256-059669?style=flat-square">
  <img alt="npm · PyPI · Docker V2" src="https://img.shields.io/badge/registries-npm%20%7C%20PyPI%20%7C%20OCI-0284c7?style=flat-square">
  <a href="https://github.com/mrzroot/hamcache/commits"><img alt="آخرین کمیت" src="https://img.shields.io/github/last-commit/mrzroot/hamcache?style=flat-square"></a>
</p>

<p align="center"><a href="https://mrzroot.github.io/hamcache/?lang=fa">سایت و پنل زنده</a> · <a href="README.md">English README</a> · <a href="CHANGELOG.md">تغییرات</a> · <a href="CONTRIBUTING.md">مشارکت</a></p>

# هم‌کش (HAMCACHE) — یک‌بار دانلود کنید. همه‌جا بسازید.

**هم‌کش** یک زیرساخت محلی و تیمی برای کش پکیج‌ها، مدیریت وابستگی‌های آفلاین و کاهش وابستگی به اینترنت ناپایدار است.

## ویژگی‌های کلیدی
- **کش محتوامحور (SHA-256)**: نگهداری بسته‌های `npm`، `PyPI` و لایه‌های `Docker Registry V2` بدون تغییر در محتوای باینری و همراه با حذف داده‌های تکراری.
- **بسته آفلاین قابل‌حمل (`.hcb`)**: خواندن ۶ نوع فایل قفل (`package-lock.json`، `pnpm-lock.yaml`، `yarn.lock`، `requirements.txt`، `poetry.lock`، `uv.lock`)، ساخت آرشیو تأییدشده و بازیابی بدون اینترنت.
- **ادغام درخواست‌های هم‌زمان**: در صورت درخواست هم‌زمان چند کاربر یا CI، فقط یک بار از بالادست دریافت می‌شود.
- **امنیت پیش‌فرض**: اجرا روی `127.0.0.1:4873`، اجباری‌شدن توکن در شبکه LAN، محافظت در برابر SSRF و Path Traversal، و بررسی یکپارچگی SHA-256 هنگام هر خواندن.

## شروع سریع
```bash
hamcache start --quota-mb 4096
npm config set registry http://127.0.0.1:4873/npm/
pip install --index-url http://127.0.0.1:4873/pypi/simple/ pydantic
```

برای راهنمای کامل به [docs/USER_GUIDE.md](./docs/USER_GUIDE.md) و [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) مراجعه کنید.
