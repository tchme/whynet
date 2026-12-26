<div align="center">

# WhyNet

**Сайт не открывается, игра зависает или прерывается звонок? WhyNet проверит соединение, объяснит вероятную причину и подскажет, что делать дальше.**

[![Релиз](https://img.shields.io/github/v/release/tchme/whynet?color=2859df&label=WhyNet)](https://github.com/tchme/whynet/releases/latest)
![Windows 10 и 11](https://img.shields.io/badge/Windows-10%20%7C%2011-2859df)
[![MIT](https://img.shields.io/badge/License-MIT-2859df)](LICENSE)

**[Скачать whynet.exe](https://github.com/tchme/whynet/releases/latest/download/whynet.exe)** · [Что нового](https://github.com/tchme/whynet/releases/latest) · [English](#english)

![WhyNet 1.1.0 в тёмной теме. На экране проверки сайта видны четыре режима и переключатель темы рядом с версией.](docs/screenshot.png)

</div>

Запусти **whynet.exe** без установки. По умолчанию интерфейс на русском. Нажми **English**, чтобы переключить окно и отчёты на английский. При первом запуске включена тёмная тема. Нажми на солнце рядом с номером версии, чтобы перейти на светлую. WhyNet запомнит выбор.

Файл не подписан, поэтому Windows может показать предупреждение «Неизвестный издатель». Для обычной проверки права администратора не нужны. Windows может запросить их для записи FPS, проверки UDP, сбора доменов через DNS и SNI, замера трафика программ и некоторых исправлений сети.

## С чего начать

| Что происходит | Что выбрать | Что сделать |
|---|---|---|
| Сайт не открывается или пропали картинки | **Сайт** | Введи адрес и нажми «Проверить». |
| Непонятно, не работает один сайт, часть или весь интернет | **Сайт** | Нажми «Проверить популярные сайты». |
| В игре скачет пинг или замирает картинка | **Игры** | Нажми «Начать замер» и вернись в игру. В момент сбоя нажми **Ctrl + Alt + L**. |
| Не работает звонок в Discord, игра или лаунчер | **Программа** | Открой программу, выбери её в списке, нажми «Начать запись» и повтори действие, которое не получается. |
| Сразу несколько сайтов или программ не выходят в интернет | **Windows** | Нажми «Проверить Windows». Сама проверка ничего не меняет. |
| При прокрутке библиотеки Steam пустые иконки | **Программа** | Выбери Steam и включи «Прокрутка библиотеки Steam». Игру можно выбрать после записи. |
| Когда растёт пинг, хочется узнать, кто занимает канал | **Игры** или **Инструменты** | Включи «Показать трафик всех программ». Сравни приём и отдачу в момент задержки. |
| Картинки в библиотеке Steam появляются с задержкой | **Программа** | Выбери Steam, игру и «Хронология задержки». Отметь открытие страницы игры и появление картинки. |
| Загрузка игры время от времени останавливается | **Программа** | Выбери лаунчер и «Медленное скачивание». Запиши 30–60 секунд загрузки. |
| Интернет ненадолго пропадает | **Инструменты** | Включи «Поиск обрывов» на 15 минут, час или три часа. |
| Соединение уже восстановилось | **Инструменты** | Открой «Журнал Windows» за час или сутки. |
| Один сервер отвечает через раз | **Инструменты** | В «Проверке сервера» укажи домен или публичный IP. Сравни от 10 до 30 попыток. |
| Сайт или сервис иногда перестаёт отвечать | **Инструменты** | В «Поиске обрывов» укажи домен. Можно выбрать Steam, Discord или YouTube. |
| Нужно сравнить сегодняшнюю проверку с прошлой | **Отчёты** | Перетащи в окно два файла `.md`, начиная с более раннего. |

WhyNet различает больше 70 причин сетевых сбоев. Начни с вывода и совета. Кнопка **«Подробнее»** откроет замеры и технические данные. Если часть проверок не завершилась, WhyNet укажет, каких данных не хватает.

### Сайт и браузер

WhyNet проверяет выход в интернет, поиск адреса сайта (DNS), подключение, защищённое соединение (TLS) и ответ страницы. Так можно заметить проблемы с прокси, неверные часы, ошибку сертификата, подмену DNS, ограничения по имени сайта (DPI), блокировку провайдером или лимит запросов. Проверка сайта работает по HTTPS на порту 443.

- **Не загружаются отдельные файлы.** В «Подробнее» видно, какой файл задержался и где ушло время. WhyNet отдельно проверяет до 20 серверов страницы, начиная с проблемных. В таблице видны пинг, потери за пять попыток, скорость и ошибки загрузки. Реклама и счётчики отмечаются отдельно.
- **Почему долго нет картинок?** При автоматической проверке WhyNet показывает время до первого содержимого, число успешных запросов картинок и время прихода последней полученной картинки. Запросы, которые ещё шли к концу замера, отмечены отдельно.
- **Какой DNS выбрать для картинок?** При сетевом сбое или долгом ожидании ответа WhyNet может сравнить текущий DNS с Google, Cloudflare и Quad9 по HTTPS (DoH). Он дважды запрашивает адреса и пробует получить первые 16 КБ одной картинки. Совет появится, если текущий вариант подвёл в обоих раундах, а по другим адресам прошли все попытки. Результат относится к этой картинке и текущей сети. Настройки остаются прежними.
- **Что изменилось после смены сети?** Нажми «Повторить и сравнить» под результатом. WhyNet ещё раз проверит ту же страницу в фоне и покажет оба результата в окне и в отчёте. Настройки сети программа не меняет.
- **Вчера сайт работал?** Включи «Историю проверок» на вкладке «Сайт». Если страница уже загружалась успешно, под результатом появится сравнение с той проверкой. В истории есть график времени ответа по домену. В избранное можно добавить до 20 доменов даже с выключенной историей.
- **Непонятно, сломан один сайт или всё сразу.** Нажми «Проверить популярные сайты». WhyNet проверит 12 известных российских и зарубежных сайтов (без картинок и видео) и скажет, не работает ли весь интернет, часть сайтов или один. Нажми на сайт в списке, чтобы проверить его полностью. Один молчащий сайт WhyNet не считает блокировкой.
- **Нужно войти, пройти проверку на робота или запустить видео.** Включи «Открыть в отдельном окне» до начала проверки. Повтори действие в открывшемся браузере.
- **У WhyNet всё работает, а в твоём браузере нет.** Нажми «Разобрать мой браузер». Открой в браузере **F12 → Сеть → Все**, обнови страницу и скопируй все запросы в формате HAR. Лимит записи — 200 МиБ. Первая страница записи должна использовать HTTPS на порту 443. Для неё нужно хотя бы пять пригодных сетевых запросов. Отменённые запросы с `net::ERR_ABORTED` входят в общий счётчик, но не в этот минимум.

**Перед импортом HAR** убедись, что доверяешь источнику. WhyNet разбирает файл на этом компьютере. Если домен и путь совпадают с последней проверкой, WhyNet использует её результат. В остальных случаях он автоматически проверит страницу из HAR без параметров и фрагмента адреса. Вставь HAR, нажми «Выбрать файл…» или перетащи файл `.har` в окно сравнения. В окне есть инструкции для Chromium и Firefox.

**При ошибке QUIC в записи** WhyNet может запросить один подходящий статический файл по HTTP/3 и HTTP/2 без параметров адреса, cookies и заголовков браузера. По каждому протоколу он читает до 64 КиБ. Даже если подключение по QUIC удалось, передача файла может прерваться. Успешный повтор не гарантирует загрузку всей страницы и не объясняет причину прежнего сбоя. [Как устроено сравнение](docs/quic-transfer.md).

Для автоматической загрузки страницы нужен Edge, Chrome, Brave или Vivaldi. Если ни одного из них нет, остальные этапы проверки сайта всё равно доступны. Из Opera и Яндекс Браузера можно передать запись HAR.

### Игры, пинг и FPS

Адрес игрового сервера необязателен. Без него WhyNet проверит роутер, сеть провайдера и доступ в интернет. Если знаешь адрес, введи его перед замером.

1. Включи **«Записывать FPS»**, если хочешь сравнить задержку сети с частотой кадров.
2. Начни замер и поиграй 2–3 минуты. **Ctrl + Alt + L** поставит отметку даже внутри игры. Можно отметить сбой с небольшим опозданием.
3. Нажми **«Готово»**. Кнопка станет доступна через 30 секунд. Если не остановить запись вручную, она завершится через час.
4. Нажми **«Пик задержки»** или наведи указатель на график. Пинг и FPS показаны для одного момента. Во время записи видна текущая оценка FPS, в результате — минимум за каждый интервал. Пробел в линии FPS может означать, что игра была свёрнута.

Если пинг подскочил, а FPS остался ровным, посмотри, на каком участке выросла задержка. Если упал только FPS, проверь загрузку процессора и зависания кадров. В **«Подробнее»** есть «Полосы» и «Линии», потери пакетов, маршрут и данные Wi-Fi, когда они доступны. Если на пинги отвечает сам VPN-клиент, результат может быть неполным.

**«Показать трафик всех программ»** доступно в «Играх» и при поиске обрывов. WhyNet считает входящий и исходящий трафик по программам. В окне видны имена процессов, в отчёте остаются номера. Совпадение по времени помогает выбрать, что проверить дальше.

**«Собрать общую хронологию»** объединяет замеры с сетевыми событиями Windows за время записи. В «Программе» на той же шкале видны твои отметки, ожидание соединений и паузы UDP, если включена его запись.

После изменения подключения нажми **«Проверить ещё раз и сравнить»**. Например, так можно сравнить Wi-Fi с кабелем.

Если звонок прерывается во время скачивания игры, открой **«Игры» → «Пинг под нагрузкой»**. Выбери общий лимит в 16, 64 или 256 МиБ и запусти тест, когда можно ненадолго занять канал. WhyNet сравнит пинг до роутера и двух внешних адресов в покое, при скачивании и при отдаче. Тест использует `speed.cloudflare.com` и отправляет сгенерированные байты. Служебный трафик идёт сверх лимита. Если передача завершится слишком быстро, WhyNet отметит, где не хватило данных.

### Программы и звонки

Обычно достаточно 15–20 секунд записи. WhyNet показывает адреса и порты серверов, владельцев сетей, ответы на TCP-подключения, пинг и признаки блокировки по имени. Если используется zapret, в подробностях можно проверить, какие серверы он охватывает.

**К каким доменам обращалась программа?** Перед обычной записью можно включить «Домены программы · DNS и SNI». Если отклонишь запрос прав администратора (UAC), запись TCP продолжится. После начала записи открой новый раздел программы. В новых TCP-соединениях по IPv4 WhyNet ищет имя сервера, которое программа отправляет в начале TLS (SNI). Оно может быть скрыто. Имя из кэша DNS или сертификата — лишь подсказка, поскольку один IP могут использовать разные сайты. В отчёт попадают домены без адресов страниц и содержимого пакетов.

**Пропадают обложки в Spotify?** WhyNet отдельно запрашивает одну и ту же публичную обложку с трёх серверов без входа в аккаунт. На трёх других он проверяет только ответ HTTPS. По результату этой проверки нельзя узнать, обращался ли сам Spotify к серверу и загрузил ли он обложку. [Подробнее о доменах и обложках](docs/app-domains.md).

Если в библиотеке Steam запаздывают иконки или фоны, выбери **Steam** в разделе **«Программа»**, начни запись и прокрути библиотеку. Открой игру с пустой иконкой и нажми **Ctrl+Alt+L**, пока картинки нет. Можно также нажать **«Сейчас тормозит»** в WhyNet. Через несколько секунд нажми **«Готово»** и открой **«Подробнее»**.

Для каждой отметки WhyNet сопоставляет отклик окна, нагрузку и сетевые события за 10 секунд до нажатия и секунду после. В Steam он также проверяет небольшую выборку файлов кэша и новые ошибки WebHelper. Выборка может относиться к другим играм. В отчёт входят названия распознанных дополнений, без заголовков окон, строк журналов и путей к картинкам. WhyNet ничего не отключает.

- **Для прокрутки библиотеки** включи «Прокрутка библиотеки Steam» до записи. Листай список, отметь задержку и заверши запись. Выбери игру из списка изменений, найди по названию или введи AppID. Можно проверить несколько игр подряд. Время изменения файла в кэше и момент, когда Steam показал картинку, могут различаться. WhyNet не записывает экран и не сохраняет названия выбранных игр или AppID в отчёте.
- **Для конкретной игры** включи «Проверить картинки конкретной игры», введи название или AppID. WhyNet проверит, были ли иконка и фон в кэше до записи, что изменилось и сколько времени заняли чтение и декодирование. Сами файлы остаются на месте. Отдельная галочка разрешает запросить у Steam до двух известных картинок. Сервер увидит AppID и имена файлов. В отчёт они не попадут.
- **Для сравнения** сначала запиши обычную работу. Нажми «Записать замедление и сравнить» и повтори похожее действие в той же программе. В Steam можно выбрать другую игру. В таблице и отчёте увидишь разницу в ожидании TCP, ошибках WebHelper, нагрузке на процессор и отклике окна.
- **Для редких задержек** включи «Поймать проблему в фоне». WhyNet свернётся в трей. Нажми **Ctrl+Alt+L** при задержке. В результат попадут до 60 секунд до нажатия и ещё 10 секунд после него. Нажми значок в трее, чтобы вернуться. В фоне записываются TCP и показатели программы в памяти, без снимков экрана и автоматической записи истории. Для UDP используй обычную запись.

Для голоса в Discord и игрового трафика включи **«Проверять звонки и игры (UDP)»** до начала записи. Повтори звонок или зайди в игру. WhyNet проверит, приходят ли ответы и есть ли паузы в потоке.

Для **«Хронологии задержки»** нажми **Ctrl+Alt+L** при открытии страницы игры и ещё раз, когда появится картинка. Можно сделать несколько попыток. WhyNet сопоставит отметки с изменениями иконки и фона, подключениями Steam, ошибками WebHelper и откликом окна. Экран не записывается. Проверка файлов на сервере включается отдельно.

Для **«Медленного скачивания»** запусти загрузку в самой программе. На графиках можно выбрать одну секунду и сравнить входящий трафик программы, её нагрузку на процессор и занятость дисков всего компьютера. Пауза при высокой нагрузке может совпасть с распаковкой. По этим данным нельзя точно установить, какая программа заняла диск.

### Инструменты

- **Поиск обрывов** фиксирует время сбоя и восстановления ответов, сравнивает два внешних адреса с роутером и DNS, ищет повторяющиеся интервалы. Оставь WhyNet открытым. Замер можно завершить досрочно.
- **Наблюдение за сайтом** добавляет к поиску обрывов проверку DNS, TCP, TLS и HTTP раз в 30 секунд. WhyNet запрашивает только заголовки главной страницы по HTTPS. Путь и параметры ссылки не используются. Работа главной страницы не гарантирует, что звонки или загрузка картинок тоже работают.
- **Журнал Windows** показывает сетевые события, в том числе за время, когда WhyNet был закрыт. В отчёт попадут время, тип события и его код. Имена сетей, устройств и текст сообщений остаются за пределами отчёта.
- **Проверка сервера** заново устанавливает соединение и запрашивает заголовки корня сайта по HTTPS. В таблице видны этап, IP и длительность каждой попытки. Путь, параметры ссылки, файлы и cookies не передаются. Сервер видит обычные запросы с твоего IP.

Если данных мало, WhyNet предложит подходящую проверку и объяснит зачем. Например, после слишком короткой передачи можно отдельно подтвердить повтор теста с лимитом 64 или 256 МиБ. Дополнительный трафик автоматически не запускается.

### Проверка сети и исправления Windows

WhyNet проверяет адаптер, адрес и маршрут, DNS, прокси, файл `hosts`, TCP, IPv6, MTU, часы и программы, которые могут влиять на соединение. Перед подтверждением виден список изменений. После исправления WhyNet повторяет проверку. Если ты перешёл сюда из результата проверки сайта, можно сразу проверить исходный адрес ещё раз.

В разделе **«Замеры сети»** раскрой любую из восьми строк. За один запуск WhyNet проверит пропуски ответов и скачки пинга до роутера и двух внешних адресов, повторит DNS-запросы, измерит нагрузку на адаптер, прочтёт сетевые события за сутки, отправит пакеты разного размера без фрагментации, сравнит IPv4 и IPv6 и проверит файлы на пяти CDN, включая обложки и иконку Steam.

Поставь галочку **«Показать трафик по программам»** перед запуском, если хочешь увидеть, кто занимал канал во время скачка пинга. Windows запросит права администратора только для этого замера. При отказе останутся общие скорости приёма и отдачи. В сохранённом отчёте программы обозначены номерами.

Когда сеть работает нормально, после проверки нажми **«Запомнить исправное состояние»**. При следующей проверке WhyNet покажет изменения DNS, прокси, VPN, маршрутов, скорости подключения, MTU, TCP и `hosts`. Образец хранится на этом ПК под защитой Windows. Его можно обновить или удалить. Сравнение ничего не меняет в настройках.

**«Вернуть как было»** восстанавливает только настройки, для которых сохранились прежние значения. Очистку кэшей, получение нового адреса по DHCP и корректировку времени отменить нельзя.

## Отчёт и приватность

В разделе **«Отчёты»** открой один или два полных файла `.md` WhyNet размером до 16 МиБ каждый. Можно сравнить результаты и прочитать исходный текст. **«Подготовить повтор»** переносит доступные параметры в форму. Саму проверку запускаешь ты. Открытие файла не отправляет его в сеть.

После замера в **«Играх»** или **«Поиска обрывов»** нажми **«Подготовить обращение в поддержку»**. Проверь текст, скопируй его или сохрани HTML с графиками. WhyNet не отправляет обращение провайдеру. [Как устроены отчёты и сравнение](docs/reports.md).

В разделе **«Помощь»** видна версия правил диагностики. Обычно WhyNet использует встроенные правила. Если при сборке настроен [издатель правил](docs/rule-updates.md), можно отдельно скачать подписанное обновление, подтвердить установку или вернуть прежнюю версию. Издатель увидит IP-адрес. Проверяемый сайт и отчёт ему не передаются. Готовые отчёты и правила исправления Windows останутся прежними.

**Проверка из другой сети** выключена, пока не настроен [свой сервер сводок](docs/second-network.md). После отдельного подтверждения WhyNet получает один общий файл и ищет домен на этом ПК. Сервер видит IP, но не получает адрес проверяемого сайта и отчёт. Замер главной страницы из одной сети не доказывает, что сайт работает у всех.

История по умолчанию выключена. Если её включить, WhyNet хранит на этом ПК до 100 результатов в `%LOCALAPPDATA%\whynet\sites.json`. В файле видны домены, время, диагнозы и замеры. Для сопоставления страниц сохраняется хеш пути. Ссылки с параметрами, фрагментом или данными входа, проверки в видимом окне и анализ HAR пропускаются. Отключение записи сохраняет старые результаты. «Очистить историю» удаляет их и оставляет избранное.

Нажми **«Сохранить отчёт для ИИ»**, проверь содержимое и сохрани Markdown-файл или скопируй текст. В начале отчёта уже есть вопрос для ИИ. Если хочешь, прикрепи файл к чату с ChatGPT или Claude. WhyNet сам отчёт не отправляет.

- В отчёте Markdown по умолчанию скрыты внешний IP, имя компьютера и пользователя. В адресах отчёта о сайте скрыты параметры, фрагменты и данные для входа. **Домены и пути остаются видны.** Проверь их перед отправкой. В консоли `-json` выводит исходные адреса и адреса перенаправлений без маскирования, даже если `-save` одновременно сохраняет отчёт с маскированием.
- Файл HAR остаётся на компьютере. Для сравнения WhyNet может запросить страницу или отдельный файл. Из записи он берёт адреса, типы запросов, статусы, ошибки и время. Например, для `/img/logo.png?size=2#top` с ошибкой HTTP 404 в отчёт попадут путь `/img/logo.png` и код 404. WhyNet пропускает cookies, заголовки и тела ответов из HAR. Скрытый браузер работает без входа и синхронизации. После проверки WhyNet удаляет временный профиль.
- Телеметрии нет. Во время проверки WhyNet обращается к проверяемым серверам, независимым DNS-серверам (1.1.1.1 и 8.8.8.8) и Cloudflare для определения внешнего IP и провайдера. Независимым DNS-серверам уходят адрес проверяемого сайта и, при проверке Windows, имена из файла `hosts`, по адресам которых отвечает другой сайт. Имена локальной сети не отправляются. При запуске он проверяет обновления на GitHub. Установка требует подтверждения и сверки SHA-256 с релизом.
- Проверка Windows обращается к [фиксированным контрольным адресам](docs/windows-measurements.md) и запрашивает начало общедоступных файлов Steam, jsDelivr и cdnjs по HTTPS. Запускать Steam не нужно. Содержимое библиотеки и данные учётной записи в этой проверке не используются.
- При сравнении DNS для картинки WhyNet запрашивает имя её сервера через систему и отдельно по HTTPS у `dns.google`, `cloudflare-dns.com` и `dns.quad9.net`. Для повторной загрузки он выбирает один статический HTTPS-файл без параметров и данных для входа. Cookies и заголовки браузера не передаются. Ссылки из импортированной записи HAR для этого не используются.
- Если TLS не сработал, WhyNet может запросить корень сайта по HTTP для распознавания страницы блокировки. Встроенная проверка и скрытый браузер останавливают переходы с HTTPS на HTTP. В отдельном окне браузер может отправить адрес по незашифрованному HTTP. Перед каждым запуском этого режима появится предупреждение.

## Сборка и консоль

Для сборки в Windows нужны Go 1.26.12 или новее, Node.js 22.12+ с npm, [Wails v2](https://wails.io) и WebView2. [Подготовка окружения и команды](docs/development.md).

```powershell
go test ./...
go vet ./...
node --test frontend/src/*.test.mjs
wails build
```

Готовый файл — `build/bin/whynet.exe`. Проверки можно запустить и из консоли.

```powershell
go run ./cmd/whynet-cli -save example.org
go run ./cmd/whynet-cli -app -for 20s discord
go run ./cmd/whynet-cli -app -watch steam
go run ./cmd/whynet-cli -app -steam-game 730 -for 20s steam
go run ./cmd/whynet-cli -app -timeline -steam-game 730 -for 30s steam
go run ./cmd/whynet-cli -app -download -for 60s steam
go run ./cmd/whynet-cli -monitor 15
go run ./cmd/whynet-cli -monitor 60 -correlate -traffic example.org
go run ./cmd/whynet-cli -events 24
go run ./cmd/whynet-cli -series 10 example.org
go run ./cmd/whynet-cli -live -for 3m
go run ./cmd/whynet-cli -load 16
go run ./cmd/whynet-cli -health
go run ./cmd/whynet-cli -health -traffic -save
go run ./cmd/whynet-cli -sites
```

Для записи UDP добавь `-udp` после `-app`, для кадров — `-frames` после `-live`. Команда `-health` проверяет настройки Windows и качество связи. Флаг `-traffic` добавляет разбивку трафика по программам. Исправления доступны в окне приложения.

Заменяй `730` на нужный AppID. Для проверки картинок на серверах Steam добавь `-steam-online` перед именем программы. Команда `-load 16` сразу запускает тест с лимитом в 16 МиБ.

[Архитектура](docs/architecture.md) · [Каталог диагнозов](docs/diagnoses.md) · [Известные проблемы](docs/bugs.md) · [Лицензия MIT](LICENSE)

Список рекламы и трекеров — [StevenBlack/hosts](https://github.com/StevenBlack/hosts) ([MIT](rules/ads-LICENSE.txt)). Шрифты Golos Text и JetBrains Mono поставляются через Fontsource по лицензии SIL OFL.

---

<a id="english"></a>

# WhyNet — English

**A website won’t load, a game freezes or a call keeps cutting out? WhyNet checks the connection, explains the likely cause and suggests what to try next.**

**[Download whynet.exe](https://github.com/tchme/whynet/releases/latest/download/whynet.exe)** · [Release notes](https://github.com/tchme/whynet/releases/latest) · [Русский](#whynet)

![WhyNet 1.1.0 in dark mode with all four checks and the theme switch next to the version number](docs/screenshot.png)

Run **whynet.exe** on Windows 10 or 11 without installing it. The default language is Russian. Select **English** to switch the interface and reports. The choice is saved on this PC. Dark mode is on by default. Click the sun next to the version number to switch to light mode. WhyNet remembers your choice.

The executable is unsigned, so Windows may display an “unknown publisher” warning. Basic checks run without administrator rights. Windows may ask for elevation to record FPS, UDP, app domains via DNS and SNI or per-app traffic, and for some network repairs.

## Where to start

| Symptom | Choose | What to do |
|---|---|---|
| A page or its images won’t load | **Site** | Enter the address and click “Check”. |
| Unclear whether one site, some sites or the whole internet is down | **Site** | Click “Check popular sites”. |
| Ping spikes or the game freezes | **Games** | Click “Start recording”, return to the game and press **Ctrl + Alt + L** when it lags. |
| A Discord call, game or launcher fails | **App** | Open the app, select it, click “Start recording” and reproduce the issue. |
| Several sites or apps are offline | **Windows** | Click “Check Windows”. The check itself changes nothing. |
| Icons are missing while scrolling Steam | **App** | Select Steam and enable “Steam library scrolling”. Choose the game after recording. |
| Ping rises while other apps transfer data | **Games** or **Tools** | Enable “Show traffic for all apps”. Check incoming and outgoing rates at the time of the spike. |
| Steam library images appear late | **App** | Choose Steam, a game and “Delay timeline”. Mark opening its page and seeing the image. |
| A download keeps pausing | **App** | Choose the launcher and “Slow download”. Record 30–60 seconds. |
| Internet access drops briefly | **Tools** | Start connection monitoring for 15 minutes, one hour or three hours. |
| The connection has already recovered | **Tools** | Check Windows events over the last hour or day. |
| One server works intermittently | **Tools** | Enter a domain or public IP under “Server test”. Compare 10–30 attempts. |
| A website or service sometimes stops responding | **Tools** | Enter a domain in “Connection monitoring” or choose Steam, Discord or YouTube. |
| Compare an older check with a new one | **Reports** | Drop two `.md` files into the window, earlier check first. |

WhyNet can identify more than 70 causes of connection problems. Start with the result and advice. Open **“Details”** for measurements and technical evidence. WhyNet flags incomplete checks and explains what it could not verify.

### Websites and browsers

WhyNet checks local connectivity, DNS, the server connection, TLS and the HTTP response. It can identify proxy issues, incorrect system time, certificate errors, DNS tampering, name-based filtering (DPI), ISP block pages and rate limits. Site checks use HTTPS on port 443.

- **Missing files.** Details shows which files were slow or failed and which stage took time. WhyNet checks up to 20 content servers per page, prioritizing those with problems. The table shows ping, losses over five attempts, speed and request failures. Ads and trackers are marked separately.
- **Why are images slow to appear?** The automatic browser check reports when the first content appeared, how many image requests succeeded and when the last successful image arrived. It lists requests still in progress at the end of observation separately.
- **Which DNS service can help images load?** When an image fails on the network or takes a long time to answer, WhyNet can compare the current resolver with Google, Cloudflare and Quad9 over HTTPS (DoH). It looks up addresses twice and requests the first 16 KB of the same image. A suggestion requires failures in both rounds with the current resolver and success on every attempt with a separate set of addresses. The result applies to this image and network. Settings stay unchanged.
- **What changed after switching networks?** Click “Repeat and compare”. WhyNet rechecks the same page in the background and shows both results in the window and report. It leaves network settings alone.
- **Worked yesterday?** Enable site history. Compare the current result with the last successful load of the same page and view HTTP timings by domain. Up to 20 favorite domains can be saved even with history off.
- **One site or everything?** Click “Check popular sites”. WhyNet checks 12 well-known Russian and foreign sites, without images or video, and says whether the whole internet is down, some sites or just one. Click a site in the list to check it fully. A single silent site is never called a block.
- **Sign-in, bot checks or video playback.** Enable “Open in a separate window” before the test and repeat the action in the browser window.
- **Only your browser has the problem.** Click “Check my browser”. In your browser, open **F12 → Network → All**, reload and copy all requests as HAR. The limit is 200 MiB. The first page must use HTTPS on port 443 and have at least five usable network requests. Cancelled requests marked `net::ERR_ABORTED` appear in the total but do not count toward that minimum.

**Before importing a HAR**, make sure you trust its source. WhyNet parses the file on this PC. Unless your last check covered the same domain and path, WhyNet automatically checks the recorded page without its query or fragment. Paste the HAR, click “Choose file…” or drop a `.har` file into the comparison window. It includes instructions for Chromium and Firefox.

**If the HAR shows a QUIC error**, WhyNet may request one eligible static file over HTTP/3 and HTTP/2 without URL parameters, cookies or browser headers. It reads up to 64 KiB per protocol. A QUIC connection can succeed while the file transfer stalls. A successful retry cannot establish why the earlier request failed or whether the whole page loads. [How the comparison works](docs/quic-transfer.md).

Automatic page loading requires Edge, Chrome, Brave or Vivaldi. Other site checks still work without them. You can import HAR records from Opera and Yandex Browser.

### Games, ping and FPS

The game server address is optional. Without it, WhyNet checks the router, ISP and internet. If you know the address, enter it before starting.

1. Enable **“Record FPS”** to compare frame rate with network latency.
2. Start a measurement and play for 2–3 minutes. **Ctrl + Alt + L** marks a hitch even in-game. You can mark it a few seconds late.
3. Click **“Done”**. This becomes available after 30 seconds. Recording stops automatically after one hour.
4. Click **“Latency peak”** or hover over the graph to read ping and FPS at the same time. Live FPS is an estimate. The final graph shows the minimum FPS per interval. Gaps can indicate the game was in the background.

If ping spikes while FPS stays steady, check where the delay first appeared. If only FPS drops, check CPU load and frame stalls. **“Details”** includes lane and line views, packet loss, route and Wi-Fi data when available. Results may be inconclusive if a local VPN client answers the pings itself.

**Show traffic for all apps** is available during a game measurement or connection monitoring. WhyNet counts downloads and uploads by app. The window shows process names and reports replace them with numbers. Simultaneous events can suggest what to test next.

**Build a shared timeline** aligns measurements with Windows network events during the recording. In **App**, the same timeline includes your marks, connection waits and gaps in UDP if UDP recording is enabled.

After changing your connection, click **“Repeat and compare”** to repeat the measurement and compare results, for example on Wi-Fi and Ethernet.

If downloading a game interrupts a call, open **Games → Latency under load**. Pick a total budget of 16, 64 or 256 MiB and start the test when you can spare bandwidth. WhyNet compares idle, download and upload ping times to the router and two external addresses. It uses `speed.cloudflare.com` and uploads generated bytes. Protocol overhead is extra. The table flags transfers that ended too quickly for a comparison.

### Apps and calls

Usually 15–20 seconds of recording is enough. WhyNet shows server addresses and ports, network owners, TCP connection outcomes, ping and signs of name-based filtering. If you use zapret, Details shows its server coverage.

**Which domains did the app contact?** For a regular recording, you can enable “App domains · DNS and SNI”. If you decline the administrator prompt (UAC), TCP recording continues. Open a new section in the app after recording starts. On new IPv4 TCP connections, WhyNet looks for the name the app sends at the start of TLS (SNI). The name may be hidden. A name from the DNS cache or a certificate is only a clue because several sites can share one IP. The report includes domains without page URLs or packet contents.

**Missing covers in Spotify?** Without signing in, WhyNet requests the same public cover from three servers in a separate check. It checks three others for an HTTPS response only. A successful test cannot tell you whether Spotify itself contacted that server or loaded the cover. [About domains and cover checks](docs/app-domains.md).

If Steam library icons or backgrounds appear late, select **Steam** under **App**, start recording and scroll the library. Open a game with a missing icon and press **Ctrl+Alt+L** while you wait. You can also click **Slow right now** in WhyNet. Wait a few seconds, select **Done** and open **Details**.

Each mark compares window response, workload and network events over the preceding 10 seconds and the next second. For Steam, WhyNet also samples image cache headers and counts new WebHelper errors. The sample may cover other games. Reports include recognized add-on names and exclude window titles, log lines and image paths. WhyNet leaves all add-ons running.

- **For scrolling the library**, turn on “Steam library scrolling” before recording. Scroll through the list, mark a delay and finish. Select a game from the changes, search by name or enter its AppID. You can inspect several games in succession. A cache file may change well before its image appears. WhyNet never records your screen or includes chosen game names or AppIDs in the report.
- **For one game**, enable “Check artwork for a specific game” and enter a title or AppID. WhyNet checks the icon and background before and after recording, then measures read and decode times. The cache stays untouched. A separate checkbox lets WhyNet request up to two known images from Steam. The server sees the AppID and filenames. Reports omit both.
- **To compare recordings**, capture normal activity, then choose “Record a slowdown and compare” and repeat a similar action in the same app. In Steam you can pick a different game. The table and report compare TCP wait times, WebHelper errors, processor load and window response.
- **For occasional delays**, turn on “Catch a slowdown in the background”. WhyNet hides in the system tray. Press **Ctrl+Alt+L** during a delay to keep up to 60 seconds before the mark and another 10 seconds after it. Click the tray icon to return. Background mode keeps TCP and app measurements in memory without screenshots or automatic history. Use regular recording for UDP.

For Discord voice or game traffic, enable **“Check calls and games (UDP)”** before recording. Start a call or join a game. WhyNet checks for replies and pauses in the stream.

For **Delay timeline**, press **Ctrl+Alt+L** when opening a game page and again when the picture appears. Repeat as needed. WhyNet lines up the marks with icon and background changes, Steam connections, WebHelper errors and window responses. This works without recording the screen. Checking Steam servers requires separate consent.

For **Slow download**, start the transfer in the app. Select a second on the charts to compare the app’s receive rate and CPU use with disk activity across the PC. A pause can coincide with unpacking. These counters cannot identify which app was using the disks.

### Tools

- **Connection monitoring** records interruptions, recoveries and recurring intervals. It compares two external addresses with the router and DNS. Keep WhyNet open. You can finish early.
- **Website monitoring** adds a DNS, TCP, TLS and HTTP check every 30 seconds. Only the HTTPS homepage headers are requested. The path and query are discarded. The homepage may still work when calls or images fail.
- **Windows events** includes network events from when WhyNet was closed. Reports contain times, event categories and codes. Network names, device names and message text are excluded.
- **Server test** opens fresh connections and requests HTTPS headers at the site root. The table shows stages, IPs and times per attempt. It omits URL paths, parameters, files and cookies. The server sees regular requests from your IP.

When evidence is limited, WhyNet can suggest a [follow-up check](docs/tools.md) and explain why. For example, a short transfer can qualify for a new 64 or 256 MiB budget. Additional traffic requires an explicit action.

### Windows network check and repairs

WhyNet checks the adapter, address and route, DNS, proxy, `hosts` file, TCP, IPv6, MTU, clock and software that may affect the connection. Review the proposed changes before confirming. WhyNet checks again after repairs. If you arrived from a website result, you can retry the original address.

Open any of the eight rows under **Network measurements**. One run checks missed replies and latency spikes at the gateway and two internet addresses, repeats DNS queries, measures adapter traffic, reads the last day of network events, sends unfragmented packets of different sizes, compares IPv4 with IPv6 and samples five CDNs including Steam covers and an icon.

Enable **Show traffic by app** before starting to see which programs were active during a latency spike. Windows asks for administrator access for that run only. Declining still leaves the overall download and upload rates. Saved reports identify programs by rank.

When your connection is working, select **Save working settings** after a check. Future checks compare DNS, proxies, VPNs, routes, link speed, MTU, TCP and `hosts`. You can replace or delete the local Windows-protected reference. Comparing settings leaves them unchanged.

**“Undo changes”** restores settings whose previous values were saved. It cannot reverse cache flushes, DHCP address renewal or clock adjustments.

## Reports and privacy

Under **Reports**, open one or two complete WhyNet `.md` files up to 16 MiB each. Compare the results or read the original text. **Prepare to repeat** fills in the available settings. You start the check separately. Opening the report keeps its contents on this PC.

After a game measurement or **Connection monitoring**, select **Prepare a support request**. Review the text and copy it or save an HTML file with charts. WhyNet never sends the request to your ISP. See [reports and comparison](docs/reports.md).

**Help** shows the active diagnostic rules. The default build uses built-in rules. If the build has a [rules publisher](docs/rule-updates.md), you can download a signed update, confirm installation or roll back. The publisher sees the client's IP address. Site names and reports stay on the PC. Existing reports and Windows repair rules stay unchanged.

**Second network** is off until you configure [your own status server](docs/second-network.md). After you confirm, WhyNet downloads a common file and looks up the site on this PC. The server sees the client's IP. It receives neither the checked domain nor the report. One network's response to a root request cannot establish global availability.

History is off by default. When enabled it holds up to 100 checks on this PC in `%LOCALAPPDATA%\whynet\sites.json`. The file contains readable domains, timestamps, verdicts, measurements and a path hash for page matching. WhyNet skips URLs with queries, fragments or credentials, visible browser sessions and HAR analysis. Turning recording off keeps old entries. Clearing history keeps favorites.

Click **“Save AI report”**, review the preview and save the Markdown file or copy its text. The report starts with a prompt. You can attach it to a ChatGPT or Claude conversation yourself. WhyNet does not send the report automatically.

- Markdown reports hide the public IP, computer name and username by default. Website reports also mask URL queries, fragments and credentials. **Domains and paths remain visible.** Check them before sharing. CLI `-json` prints the original URL and redirect targets unmasked even when `-save` writes a masked report at the same time.
- The HAR stays on this PC. The comparison can contact the site or request an individual file. WhyNet reads URLs, request types, status codes, errors and timings from the HAR. For example, if `/img/logo.png?size=2#top` returns HTTP 404, the report shows the path `/img/logo.png` and status 404. WhyNet skips cookies, headers and response bodies in the HAR. The hidden browser uses a temporary profile with sign-in and sync disabled. WhyNet deletes it after the check.
- There is no telemetry. Checks contact the target servers, independent DNS resolvers (1.1.1.1 and 8.8.8.8) and Cloudflare to identify your public IP and ISP. The DNS resolvers receive the checked site's name and, during the Windows check, names from the `hosts` file whose address answers as a different site. Local network names are never sent. At startup WhyNet checks GitHub for updates. Installation requires your confirmation and a matching release SHA-256 digest.
- The Windows check uses [fixed control addresses](docs/windows-measurements.md) and requests the first bytes of public files on Steam, jsDelivr and cdnjs over HTTPS. This check runs without Steam and never reads your library or account data.
- For the image comparison, WhyNet looks up the image hostname through the system resolver and separately over HTTPS at `dns.google`, `cloudflare-dns.com` and `dns.quad9.net`. The retry uses one static HTTPS file without query parameters or embedded credentials. Browser cookies, browser headers and links from imported HAR files are excluded.
- If TLS fails, WhyNet may request the site root over HTTP to detect an ISP block page. The built-in probe and hidden browser stop HTTPS-to-HTTP redirects. A visible browser can send a URL over unencrypted HTTP. WhyNet warns you before every visible check.

## Build and CLI

On Windows, install Go 1.26.12 or later, Node.js 22.12+ with npm, [Wails v2](https://wails.io) and WebView2. See [development instructions](docs/development.md).

```powershell
go test ./...
go vet ./...
node --test frontend/src/*.test.mjs
wails build
```

The executable is written to `build/bin/whynet.exe`. You can also run checks from the command line.

```powershell
go run ./cmd/whynet-cli -save example.org
go run ./cmd/whynet-cli -app -for 20s discord
go run ./cmd/whynet-cli -app -watch steam
go run ./cmd/whynet-cli -app -steam-game 730 -for 20s steam
go run ./cmd/whynet-cli -app -timeline -steam-game 730 -for 30s steam
go run ./cmd/whynet-cli -app -download -for 60s steam
go run ./cmd/whynet-cli -monitor 15
go run ./cmd/whynet-cli -monitor 60 -correlate -traffic example.org
go run ./cmd/whynet-cli -events 24
go run ./cmd/whynet-cli -series 10 example.org
go run ./cmd/whynet-cli -live -for 3m
go run ./cmd/whynet-cli -load 16
go run ./cmd/whynet-cli -health
go run ./cmd/whynet-cli -health -traffic -save
go run ./cmd/whynet-cli -sites
```

Replace `730` with your AppID. To check the files on Steam servers, add `-steam-online` before the program name. Running `-load 16` immediately starts a test with a 16 MiB budget.

Add `-udp` after `-app` for UDP capture or `-frames` after `-live` for frame recording. The `-health` command checks Windows settings and connectivity. Add `-traffic` for the per-app breakdown. Repairs are available in the desktop app.

[Architecture](docs/architecture.md) · [Diagnosis catalog](docs/diagnoses.md) · [Known issues](docs/bugs.md) · [MIT license](LICENSE)

The ad and tracker list comes from [StevenBlack/hosts](https://github.com/StevenBlack/hosts) ([MIT](rules/ads-LICENSE.txt)). Golos Text and JetBrains Mono are bundled through Fontsource under the SIL OFL.
