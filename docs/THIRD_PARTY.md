# Использованные проекты

Основные проекты и авторы перечислены в [README](../README.ru.md#авторы-и-проекты). Здесь собраны сведения о версиях и лицензиях компонентов.

## Что вошло в сборку

| Проект и зафиксированная версия | Использование | Авторство и условия |
| --- | --- | --- |
| [Microsoft Edge WebView2 SDK 1.0.4402.50](https://www.nuget.org/packages/Microsoft.Web.WebView2/1.0.4402.50) | В Windows x64 встроенный файл `WebView2Loader.dll` загружает установленную среду WebView2 для окна Shifrus. Сама среда в комплект не входит. [Условия распространения](https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution). | © Microsoft Corporation. [Лицензия](LICENSE-WebView2.txt) и [уведомления](NOTICE-WebView2.txt). |
| [Time Travel](https://github.com/cpulvermacher/time-travel/tree/373f8d9fb37b3dacdcd11ed324a885a3eb45b065) | В `extension/src/clock.js` адаптированы расчёт даты, смещения, переходы на летнее время, форматирование и Temporal. Изменения действуют в основной странице выбранной вкладки и могут быть сброшены. | © 2023 Christian Pulvermacher. [Лицензия MIT](../extension/src/LICENSE-Time-Travel.txt). |
| [EasyList](https://github.com/easylist/easylist/tree/6e72c014258108854b489587a11cc54b990d42c3/easylist) | Отдельный статический набор ads-easy.json. [Метод обработки и исключения](ADBLOCK.md). | The EasyList authors, [CC BY-SA 3.0](https://creativecommons.org/licenses/by-sa/3.0/). |
| [RU AdList](https://github.com/easylist/ruadlist/tree/fa9118f6f3f43159b23fb022698b4ab231e2f32c/advblock) | Отдельный статический набор ads-ru.json. | Akuma, denis-ovs, Radik245, Lain_13, dimisa и [участники](../extension/src/NOTICE-Ads.txt), [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). |
| [AdAway default blocklist](https://github.com/AdAway/adaway.github.io/blob/40757f166b5d1534e67400b5b93f5c822ae84319/hosts.txt) | В `extension/src/domains.js` сохранён обработанный снимок списка. Исключены локальные и некорректные записи, повторы и поддомены уже включённых доменов. | Kicelo, Dominik Schuermann и [участники AdAway](https://github.com/AdAway/adaway.github.io/commits/master/hosts.txt). [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). [Описание изменений](../extension/src/NOTICE-AdAway.txt). |
| [AdGuard CNAME Trackers](https://github.com/AdguardTeam/cname-trackers/blob/7e363934743a97565fca97ada121478d48ff5501/data/combined_disguised_trackers_justdomains.txt) | В `extension/src/aliases.dat` локальный индекс известных поддоменов. Изменения и исключения описаны ниже. | Copyright 2021 Adguard Software Ltd. [MIT](../extension/src/LICENSE-AdGuard.txt). |
| [Link Wash](https://github.com/Its-sultan/Link_Wash/blob/cdf6c2cd2a65c5b9ffb2a5a83bc4f3845868d8fb/src/lib/rules.js) | В `extension/src/link-rules.js` адаптировано 62 ключа и три префикса. Модуль `clean-link.js` удаляет только эти параметры из копии адреса. Перенаправления, якорь, дубли и кодировка остальных параметров сохраняются. | © 2026 Link Wash contributors. [MIT](../extension/src/LICENSE-Link-Wash.txt). |
| [tldts 7.6.10](https://www.npmjs.com/package/tldts/v/7.6.10) | Используется только при генерации индекса для определения регистрируемой части домена с учётом частных суффиксов. Код парсера в расширение не входит. | Thomas Parisot, Rémi Berson. [MIT](https://github.com/remusao/tldts/blob/master/LICENSE). |

Код управления вкладками, выпадающее окно, правила фильтрации, запросы пояса и интеграция с Windows находятся в этом проекте. Список из 4 265 доменов применяется локально и учитывает поддомены. Включение фильтра не отправляет историю или адреса страниц в AdAway. Данные могут устареть, поэтому список обновляется при выпуске сборки.

## Окно для Windows x64

Подписанный Microsoft файл `build/native/x64/WebView2Loader.dll` из [пакета NuGet](https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/1.0.4402.50/microsoft.web.webview2.1.0.4402.50.nupkg) включён без изменений. SHA-256 файла равна `aab9cedc175f7c4173a864e4d8b5708ccde7a2bd5fd07ea7365e85944e6aaff3`. Это подпись библиотеки, у самого Shifrus отдельный статус подписи.

При первом открытии программа извлекает библиотеку в каталог Shifrus внутри `%LOCALAPPDATA%`. Перед загрузкой по полному пути программа повторно проверяет содержимое файла. Данные оболочки WebView2 находятся в отдельной папке `%LOCALAPPDATA%\shifrus\panel`. Если запуск WebView2 недоступен, Shifrus открывает обычное окно браузера. Для проверки этого режима задайте переменную среды `SHIFRUS_BROWSER_PANEL=1` перед запуском.

## Маршруты в версии 1.4.0

| Проект | Использование и условия |
| --- | --- |
| [Mihomo](https://github.com/MetaCubeX/mihomo/tree/Meta/component/trie) | Совместимость с форматом [доменных списков MRS v1](https://github.com/MetaCubeX/mihomo/blob/Meta/rules/provider/mrs_reader.go). Shifrus читает файлы локально собственной реализацией. Исполняемый код ядра VPN в сборку не входит. |
| [go.yaml.in/yaml/v3 v3.0.6](https://github.com/yaml/go-yaml) | Чтение полей YAML. [Лицензии](../vendor/go.yaml.in/yaml/v3/LICENSE) и [уведомление](../vendor/go.yaml.in/yaml/v3/NOTICE). |
| [klauspost/compress v1.21.0](https://github.com/klauspost/compress) | Чтение Zstandard. [Условия](../vendor/github.com/klauspost/compress/LICENSE), [xxhash](../vendor/github.com/klauspost/compress/zstd/internal/xxhash/LICENSE.txt) и [snapref](../vendor/github.com/klauspost/compress/internal/snapref/LICENSE). |

Изображение ночной Земли для этой версии создано с помощью генератора изображений OpenAI.

## Фильтр Windows в версии 1.3.0

- [txn2/txeh v1.8.1](https://github.com/txn2/txeh/tree/9ccd8b74efe6a19598be6d1fb00b57c9195779e3) используется для разбора имён и псевдонимов в существующем hosts. В комплекте [Apache License 2.0](../vendor/github.com/txn2/txeh/LICENSE). Файлы библиотеки без изменений. Управление записями, проверка и откат реализованы в Shifrus.
- Из исходного снимка [AdAway](https://github.com/AdAway/adaway.github.io/blob/40757f166b5d1534e67400b5b93f5c822ae84319/hosts.txt) выбраны 136 точных имён. Авторы — Kicelo, Dominik Schuermann и участники AdAway. Данные распространяются по [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). Адреса сгруппированы, сопоставления заменены на нулевые адреса IPv4 и IPv6. Добавлены два адреса Яндекс Метрики и региональный адрес Google Analytics. Список проверен вручную, часть адресов дополнительно сверена с [EasyPrivacy](https://easylist.to/). Сам файл EasyPrivacy не поставляется.
- Учитывались подходы [StevenBlack/hosts](https://github.com/StevenBlack/hosts), [HaGeZi](https://github.com/hagezi/dns-blocklists), [AdGuard Home](https://github.com/AdguardTeam/AdGuardHome) и [Portmaster](https://github.com/Safing/portmaster). Сторонние драйверы и службы не входят в сборку. Обновление списка выполняется при обновлении Shifrus с повторным применением правил.

## Фильтрация в версии 1.1.8

Снимок AdGuard от 28 декабря 2026 года содержал 307 332 адреса. Генератор оставил 141 913 поддоменов для 109 476 сайтов. Он исключает некорректные адреса, корни регистрируемых сайтов и группы больше 512 адресов. Последнее ограничение принято в проекте, чтобы не добавлять огромную группу за одно включение. В этом снимке пропущены группы daraz.com, omtrdc.net и actonservice.com. Для сайтов без записей второй переключатель неактивен. Прямых DNS-запросов и проверки всех существующих псевдонимов нет.

Только локальный файл `aliases.dat` хранит сжатый индекс. Для включённой вкладки в браузер передаются правила из группы текущего сайта. Текущий хост и его родительские адреса исключены. Запрос должен быть внутренним для сайта по классификации браузера. Это дополняет блокировку сторонних запросов по списку AdAway. Правила касаются изображений, скриптов, маячков и fetch/XHR. Адрес перехода в основной вкладке не меняется.

Счётчик показывает доступные браузеру совпадения текущих правил после их включения. Изменение любого из переключателей начинает отсчёт заново. Получение статистики ограничено выбранной вкладкой и не требует постоянного доступа к истории. [Описание getMatchedRules в Chrome](https://developer.chrome.com/docs/extensions/reference/api/declarativeNetRequest#method-getMatchedRules).

## Другие изученные реализации

| Проект | Что сравнивали |
| --- | --- |
| [VeloX Time Travel](https://github.com/vishwas-r/velox-time-travel) | Изменение времени одной вкладки |
| [Sinon fake-timers](https://github.com/sinonjs/fake-timers) | Тестирование времени и таймеров. Интервалы страницы оставлены работающими. |
| [DuckDuckGo Tracker Blocklists](https://github.com/duckduckgo/tracker-blocklists) | Отдельные правила и исключения для сайтов |
| [Ghostery Tracker Database](https://github.com/ghostery/trackerdb) | Классификация сервисов и владельцев доменов |

Код и данные последних четырёх проектов в сборку не включены.

## Как воспроизвести адаптацию

Все файлы расширения включены в исходники. Для обычной сборки скачивать сторонние проекты не требуется. Для повторной генерации подойдёт Node.js 24.

```sh
git clone https://github.com/cpulvermacher/time-travel.git ../time-travel
git -C ../time-travel checkout --detach 373f8d9fb37b3dacdcd11ed324a885a3eb45b065
node extension/tools/build-clock.mjs ../time-travel
node extension/tools/build-domains.mjs
npm pack tldts@7.6.10 --ignore-scripts --pack-destination ..
tar -xf ../tldts-7.6.10.tgz -C .. package/dist/index.cjs.min.js
node extension/tools/build-privacy.mjs ../package/dist/index.cjs.min.js
node --test extension/tools/extension.test.mjs extension/tools/privacy.test.mjs
go test ./...
go vet ./...
```

Первый генератор проверяет ревизию и объединяет перечисленные в нём исходные модули с `extension/tools/page-clock.in.js`. Второй проверяет исходный файл по идентификатору Git и принимает локальный путь к копии `hosts.txt` первым аргументом. При обновлении снимка нужно проверить изменения и обновить ссылки на авторов.

Генератор `build-privacy.mjs` проверяет SHA-256 парсера и идентификаторы Git обоих снимков. Воспроизвести индекс без сети можно, передав после пути к парсеру два пути к исходным файлам AdGuard и Link Wash. Разбор правил Link Wash выполняется как чтение данных. Для доменов и поиска совпадений расширение не обращается к внешним источникам.

Работа с вкладкой использует [activeTab](https://developer.chrome.com/docs/extensions/develop/concepts/activeTab), [scripting](https://developer.chrome.com/docs/extensions/reference/api/scripting) и [декларативные правила сети](https://developer.chrome.com/docs/extensions/reference/api/declarativeNetRequest). Для доступа к двум службам определения пояса используются [дополнительные разрешения](https://developer.chrome.com/docs/extensions/reference/api/permissions).

## Что изучали при проектировании

- [Privacy Badger](https://github.com/EFForg/privacybadger) и [DuckDuckGo Privacy Configuration](https://github.com/duckduckgo/privacy-configuration) помогли сравнить подходы к исключениям и совместимости сайтов. В Shifrus есть пауза для выбранной вкладки.
- [Global Privacy Control](https://github.com/w3c/gpc) используется через [штатную настройку Firefox](https://support.mozilla.org/en-US/kb/global-privacy-control).
- В [обзоре системной защиты](PRIVACY.md) описаны Portmaster, simplewall, Fort Firewall и AdGuard Home. В сборку не входят код этих проектов, сетевые драйверы и сторонние службы.

## Дополнения системного фильтра Windows

Адреса ниже взяты из открытых спецификаций приёмников событий. Shifrus использует точные имена хостов. Библиотеки поставщиков в приложение не встроены.

| Назначение | Документация |
| --- | --- |
| События приложений и записи сеансов | [Amplitude Events](https://amplitude.com/docs/apis), [Amplitude Session Replay](https://amplitude.com/docs/sdks/session-replay/browser/instrument-and-configure), [Segment EU](https://www.twilio.com/docs/segment/guides/regional-segment), [Fullstory](https://help.fullstory.com/hc/en-us/articles/360020624454-Can-I-use-Content-Security-Policy-CSP-with-Fullstory) |
| Игровая аналитика | [Unity](https://docs.unity.com/en-us/analytics/rest-api/record-event-rest-api), [GameAnalytics](https://docs.gameanalytics.com/event-tracking-and-integrations/sdks-and-collection-api/api/setup/) |
| Метрики и события веб-интерфейсов | [New Relic](https://docs.newrelic.com/docs/browser/new-relic-browser/getting-started/compatibility-requirements-browser-monitoring/), [Clarity](https://learn.microsoft.com/clarity/setup-and-installation/clarity-setup), [Clarity, дополнительный адрес](https://learn.microsoft.com/en-my/answers/questions/5497256/request-to-confirm-legitimacy-and-use-of-clarity-u) |

Для проверки совместимости учтены [сетевые требования Claude Desktop на сторонних платформах](https://claude.com/docs/third-party/claude-desktop/firewall). Общие серверы чата, авторизации и обновлений исключены из списка блокировки. По домену невозможно отделить диагностику от основного трафика, если у них общий адрес.

## Расширения 1.5.0

Код расширений Shifrus и объединённые сборки распространяются на условиях [GNU GPLv3](../extension/LICENSE). Списки фильтров, библиотеки и шрифты сохраняют свои уведомления и лицензии. Настольная программа экспортирует отдельные архивы только по команде пользователя.

| Компонент | Автор и исходный код |
| --- | --- |
| Firefox | Raymond Hill и участники [uBlock Origin 1.78.2](https://github.com/gorhill/uBlock/tree/1.78.2) |
| Chrome и Edge | Raymond Hill и участники [uBlock Origin Lite 2026.1228.1533](https://github.com/uBlockOrigin/uBOL-home/tree/2026.1228.1533) и [базовый модуль](https://github.com/gorhill/uBlock/tree/7603773c4f6b9fa08850618275adb841941ecbeb) |
| Списки | [uAssets](https://github.com/uBlockOrigin/uAssets) и авторы подключённых списков |

[Изменения и воспроизведение сборки](../extension/engine/README.md). В версии 1.5.0 прежние четыре статических набора рекламы заменены встроенными движками. Старые схемы описаны для предыдущих выпусков.
