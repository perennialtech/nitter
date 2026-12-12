# Nitter

Nitter is an [AGPLv3](LICENSE) frontend for Twitter (X), inspired by
[Invidious](https://github.com/iv-org/invidious). Browse profiles, posts and
RSS feeds without ads or JavaScript. Nitter proxies media by default.
Enabling `directMedia` or disabling `proxyVideos` can expose your IP address
to Twitter's media servers.

[Public instances](https://github.com/zedeus/nitter/wiki/Instances) ·
[Browser extensions](https://github.com/zedeus/nitter/wiki/Extensions) ·
[Screenshot](screenshot.png) · [Development](AGENTS.md)

## Run locally

Install [Go 1.27 or newer](https://go.dev/doc/install), `make` and `sassc`.

```sh
git clone https://github.com/perennialtech/nitter
cd nitter
make build
cp nitter.example.conf nitter.conf
```

Edit `nitter.conf` before starting `./nitter`. For local use, set `address`
to `127.0.0.1`, `hostname` to `localhost:8080` and `https` to `false`.
Set `hmacKey` to the output of `openssl rand -hex 32`. Open
[localhost:8080](http://localhost:8080).

For a public instance, set the public hostname and put an HTTPS reverse
proxy such as [Nginx](https://github.com/zedeus/nitter/wiki/Nginx) or
[Apache](https://github.com/zedeus/nitter/wiki/Apache) in front of Nitter.
Set `https` to match the public URL so links and cookies work.

See [configuration defaults](nitter.example.conf) and
[environment variables](nitter.example.env) for all settings and file paths.

## Sessions and search

Profiles, media and individual posts work without a sessions file through
[FxTwitter](https://docs.fxembed.com/api/). The Tweets tab excludes replies
and reposts. The default profile RSS feed includes reposts.

- Enter a handle or paste a post link to open it.
- Search recent original posts from a profile's Search tab or enter
  `from:NASA "space station"`.
- Other text searches cover community posts. Choose Latest posts, Top posts
  or Communities to change the scope.

Community search, lists and other X features need account sessions. Follow
the [session guide](https://github.com/zedeus/nitter/wiki/Creating-session-tokens)
and save one JSON object per line in `sessions.jsonl`. Keep this file private.
Set `"suspended": true` on suspended accounts to exclude them from on-demand
translation. See `guestAuth` in the configuration for guest mode.

When translation is enabled, `/i/communitynotes/rss?tr=1` uses translations
already supplied by X. Visitors can choose a theme, including the four
Catppuccin variants, under Preferences.

## Docker

Create `nitter.conf` as above or [download the example](https://raw.githubusercontent.com/perennialtech/nitter/master/nitter.example.conf)
and edit it. Create both files before mounting them so Docker doesn't create
directories in their place. Use `touch sessions.jsonl` if you have no sessions.
Give UID or GID 998 read access to both files.

From a checkout, run `docker compose up -d`. [Compose](compose.yaml) binds
to the host's loopback interface. Leave `address` set to `0.0.0.0` inside
the container. For a standalone container, run the following in the directory
with both files.

```sh
docker run -d --name nitter -p 127.0.0.1:8080:8080 \
  -v "$PWD/nitter.conf:/src/nitter.conf:ro" \
  -v "$PWD/sessions.jsonl:/src/sessions.jsonl:ro" \
  ghcr.io/perennialtech/nitter:latest
```

[Prebuilt images](https://github.com/perennialtech/nitter/pkgs/container/nitter)
support amd64 and arm64 with `latest`, `master` and full commit SHA tags.
To build your own, run `docker build -t nitter:latest .` and use
`nitter:latest` in the command above. Check logs with `docker logs -f nitter`
and health with `docker exec nitter /src/nitter healthcheck`.

## systemd

Build with `CGO_ENABLED=0 make build` so DNS works with the
[service's socket restrictions](nitter.service). The service requires
both files. Run `touch sessions.jsonl` if needed, then install as root
from the repository.

```sh
install -D -m 755 nitter /opt/nitter/nitter
cp -r public /opt/nitter/
install -d -m 700 /etc/nitter
install -m 600 nitter.conf sessions.jsonl /etc/nitter/
install -m 644 nitter.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now nitter.service
```

For guest mode, set `NITTER_GUEST_BEARER_TOKEN` in `/etc/nitter/env` with
mode 600. Restart with `systemctl restart nitter.service` after changing
files in `/etc/nitter` or replacing the binary and `public` directory.
Follow logs with `journalctl -fu nitter.service`.

## Trend locations

Use a Where On Earth ID (WOEID) for each trends tab. Some cities also
have their own IDs.

<details>
<summary>Worldwide and country WOEIDs</summary>

| Location | WOEID | Location | WOEID | Location | WOEID |
|---|---:|---|---:|---|---:|
| Worldwide | 1 | 한국 | 23424868 | Argentina | 23424747 |
| Australia | 23424748 | Belarus | 23424765 | Belgique | 23424757 |
| Brasil | 23424768 | Canada | 23424775 | Chile | 23424782 |
| Colombia | 23424787 | Danmark | 23424796 | Deutschland | 23424829 |
| Ecuador | 23424801 | España | 23424950 | France | 23424819 |
| Ghana | 23424824 | Guatemala | 23424834 | India | 23424848 |
| Indonesia | 23424846 | Ireland | 23424803 | Israel | 23424852 |
| Italia | 23424853 | Kenya | 23424863 | Latvija | 23424874 |
| Malaysia | 23424901 | México | 23424900 | Nederland | 23424909 |
| Nigeria | 23424908 | Norge | 23424910 | Österreich | 23424750 |
| Pakistan | 23424922 | Panamá | 23424924 | Perú | 23424919 |
| Philippines | 23424934 | Polska | 23424923 | Portugal | 23424925 |
| Russia | 23424936 | Singapore | 23424948 | South Africa | 23424942 |
| Sverige | 23424954 | Thailand | 23424960 | Turkey | 23424969 |
| Ukraine | 23424976 | United Kingdom | 23424975 | United States | 23424977 |
| Venezuela | 23424982 | Vietnam | 23424984 | Ελλάδα | 23424833 |
| الأردن | 23424860 | الامارات | 23424738 | البحرين | 23424753 |
| الجزائر | 23424740 | السعودية | 23424938 | الكويت | 23424870 |
| عمان | 23424898 | قطر | 23424930 | لبنان | 23424873 |
| مصر | 23424802 | 日本 | 23424856 |  |  |

</details>
