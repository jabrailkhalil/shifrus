# Шифрус · тестовые сборки 1.5.0.6

[Исходники и тесты](https://github.com/jabrailkhalil/shifrus/tree/6f30de64ed1d95b3acda2e13cd5a38df4599e472) · [Контрольные суммы SHA-256](SHA256SUMS.txt)

Эта ветка хранит промежуточные сборки и материалы проверки. Официальные версии остаются в [Releases](https://github.com/jabrailkhalil/shifrus/releases).

| Платформа | Последняя тестовая сборка |
| --- | --- |
| Windows x64 | [Shifrus-Bridge-Windows.zip](https://github.com/jabrailkhalil/shifrus/raw/refs/heads/previews/shifrus-1.5.0.6/dist/Shifrus-Bridge-Windows.zip) |
| macOS 12+, Intel и Apple Silicon | [Shifrus-Bridge-macOS.zip](https://github.com/jabrailkhalil/shifrus/raw/refs/heads/previews/shifrus-1.5.0.6/dist/Shifrus-Bridge-macOS.zip) |
| Chrome и Edge | [Архив расширения](dist/preview-1.5.0.6/Shifrus-1.5.0.6-Chrome.zip) |
| Firefox | [Архив расширения](dist/preview-1.5.0.6/Shifrus-1.5.0.6-Firefox.zip) |

Используйте отдельный профиль для проверки. Сборки без подписи разработчика. Приложение для Mac собрано на Windows с браузерной панелью, запуск на macOS не подтверждён. Оставьте системные средства защиты включёнными. В каждом комплекте приложена инструкция START.ru.txt.

## Что внутри

- [Снимки интерфейса и результаты проверок](dist/preview-1.5.0.6/checks) и [инструкция для Mac](dist/preview-1.5.0.6/MAC.ru.txt). На стенде проверялись локальные сценарии подключения. Проверки на реальном Mac и полная привязка в основной учётной записи Windows не проводились.
- [Видео](dist/preview-1.5.0.5/Shifrus-Guide.mp4) и [GIF](dist/preview-1.5.0.5/Shifrus-Guide.gif) показывают проверку файла с демонстрационным ответом VirusTotal. Настоящий API-ключ не включён.
- [История тестовых пакетов](dist), [патчи](changes) и [исследование](docs/shifrus-security-review.ru.md). Патчи отражают этапы работы от d9e5d8d. Актуальный код доступен по ссылке выше.
- [Вспомогательные сценарии и результаты тестов](qa). Это архив отдельных запусков. Для использования с исходниками относительные пути в Go overlay рассчитаны от корня проекта с папкой qa. Драйверы браузеров и внешние инструменты устанавливаются отдельно.
