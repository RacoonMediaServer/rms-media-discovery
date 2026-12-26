# rms-media-discovery

This is a backend-service, which provide ability of searching and downloading movies/TV series/music via torrent
trackers for free. Is uses a set of providers (external systems), which contents searched
information. `rms-media-discovery` could be described as web-crawler application.

## Capabilities

* searching information about movies/TV series/music;
* searching torrent files for downloading media on different torrent trackers;
* external systems accounts management;
* Prometheus monitoring.

## Packages

Some packages of source code are importable. Some useful of this:

* `client` - Swagger-generated client to the service API;
* `provider` - crawlers and API-clients for various external systems;
* `navigator` - comfortable wrapper for headless browser;
* etc.

## Providers

### Search information about movies

* [IMDB](https://www.imdb.com/) **DEPRECATED**
* [Кинопоиск](https://www.kinopoisk.ru/)
* [TMDB](https://www.themoviedb.org/)

### Search information about music

* [Deezer](https://www.deezer.com/)

### Torrent trackers

* [RuTracker.org](https://rutracker.org/)
* [Rutor](http://www.rutor.info/)
* [The Pirate Bay](https://thepiratebay.org/)
* [AniDUB](https://tr.anidub.com/)

## API

Service have RESTful JSON API, described as OpenAPI schema [here](api/discovery.yml). Auth via X-Token is supported.

## Build & Run

### Dependencies

* [MongoDb](https://www.mongodb.com/)
* [Prometheus](https://prometheus.io/) (**optional**)
* [Chromium](https://www.chromium.org/chromium-projects/)

### Admin Key

At the first run of service, admin key will be generated automatically. You can find out the key via logs or database.

### Command Line Arguments

```
./rms-media-discovery [-host host] [-port port] [-db db] [-verbose] [-help]
```

| Flag             | Default Value                       | Description               |
|------------------|-------------------------------------|---------------------------|
| `-config string` | `/etc/rms/rms-media-discovery.json` | Path to config            |
| `-verbose`       |                                     | Verbose mode              |
| `-help`          |                                     | Show help                 |

### Docker

```bash
docker build -t rms-media-discovery .
docker run -p 8080:8080 rms-media-discovery 
```

The RuTracker dump database is not copied into the image (~7 GiB). Mount it as a volume and point the service at it with
`"rutrackerIndex"` in the config or `RMS_RUTRACKER_INDEX`:

```bash
docker run -p 8080:8080 \
  -v /media/rutracker-index:/data/rutracker:ro \
  -e RMS_RUTRACKER_INDEX=/data/rutracker/rutracker-20260927.db \
  rms-media-discovery
```

If live RuTracker search fails (no account, Cloudflare, expired session, network) and the index is readable, the
provider searches the dump and returns magnet links. An empty successful live response is left empty.

## Accounts management

Some external systems need user accounts or limited API keys for providing functionality. You can register and append
they to database manually or via [API](api/discovery.yml). Each account links to external system id. They can be:

* `imdb` - [IMDB](https://www.imdb.com/) API key. You can get it [here](https://imdb-api.com/Identity/Account/Register).
* `kinopoisk` - [Кинопоиск](https://www.kinopoisk.ru/) API key. You can get i [here](https://kinopoisk.dev/)
* `2captcha` - [2Captcha](https://2captcha.com/) API Key. Needs to resolve captchas for some external systems login
* `rutracker` - [RuTracker.org](https://rutracker.org/) user account.

Best practice is use a few accounts of each external system (except 2Captcha) for avoiding ban or limits exceeds.

### RuTracker behind Cloudflare

RuTracker is protected by a Cloudflare challenge (Turnstile), which can't be passed by the headless browser, so logging in
with `login`/`password` fails with `blocked by Cloudflare challenge`. Use a ready browser session instead: sign in to
the site in a regular browser **from the same IP the service runs on**, then create the account with `cookies` and
`userAgent` fields (login and password are not needed):

```bash
curl -X POST http://localhost:8080/accounts -H 'X-Token: <admin key>' -H 'Content-Type: application/json' -d '{
  "service": "rutracker",
  "cookies": "bb_session=...; cf_clearance=...",
  "userAgent": "Mozilla/5.0 (X11; Linux x86_64) ... Chrome/153.0.0.0 Safari/537.36"
}'
```

* `cookies` is a `Cookie` request header value (DevTools → Network → any request to rutracker.org). `bb_session` and
  `cf_clearance` are the required ones.
* `userAgent` must be exactly the `User-Agent` of the browser the cookies were taken from: `cf_clearance` is bound to it
  (and to the IP). The service sends this value both when searching and when downloading `.torrent` files.
* When `cf_clearance` or `bb_session` expires, the service logs `Account '...': cookies rejected by Cloudflare` /
  `session is not authorized`, marks the account unaccessible and moves on to other accounts. To renew it, delete the
  account (`DELETE /accounts/{id}`) and create a new one with fresh cookies.

`cf_clearance` may only be accepted from the IP family it was issued for. If the host reaches rutracker.org over IPv6
(and the cookies were obtained that way), but the service gets `403` in Docker, enable IPv6 in the compose network and set
`RMS_PREFERIPV6=true` (`"preferIPv6": true` in the config). Docker gives containers a ULA address (`fd00::/8`), and by
RFC 6724 the Go resolver then prefers IPv4 even though IPv6 works (`curl` from Alpine will not show this). With the
option on, outgoing HTTP connections try IPv6 first (5 s) and fall back to the default behaviour.

The provider can be checked without the rest of the service (database, config):

```bash
RUTRACKER_COOKIES='bb_session=...; cf_clearance=...' RUTRACKER_UA='Mozilla/5.0 ...' \
  go run ./cli/rutracker -query "Матрица" -download
```