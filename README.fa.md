# هم‌کش (HAMCACHE) — یک‌بار دانلود کنید. همه‌جا بسازید.

[صفحهٔ معرفی پروژه](https://mrzroot.github.io/hamcache/?lang=fa)

[English README](./README.md)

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
