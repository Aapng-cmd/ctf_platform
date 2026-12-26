# CTF platform

A CTFd-like platform in Go and Gin: setup wizard, users and teams, Jeopardy challenges, scoreboard, pages, notifications, and Attack-Defense.

The navbar switches the interface between Russian and English. The choice is stored in the browser (`localStorage`, key `ctf_lang`). Russian is the default.

Russian guide: [README_ru.md](README_ru.md).

## Run

```bash
cp .env.example .env
# set SECRET_KEY, POSTGRES_PASSWORD and REDIS_PASSWORD in .env
docker compose up --build
```

The site is served over HTTPS on the local name in `CERT_DOMAIN` (default `ctf.local`). Add the server IP to each machine's hosts file:

```text
10.0.0.5  ctf.local
```

Open [https://ctf.local](https://ctf.local) and finish `/setup`. Port 80 and any other Host redirect to that name. The certificate is self-signed; copy `ca.crt` from the `certs` volume (`docker compose cp nginx:/etc/nginx/certs/ca.crt ca.crt`). Postgres and Redis are not published on the host.

A local process without Docker still listens on `http://127.0.0.1:8000`.

Accounts, challenges, rounds, checks and steals are in Postgres 16. Attack-Defense flags are in Redis 7. Jeopardy flags stay in Postgres.

## Time

One timezone is shared by the whole event. Pick it during setup and under **Admin → Config** from the city list. The label follows the interface language: "Москва UTC+3" or "Moscow UTC+3". The offset follows the current daylight-saving rules.

Every shown date and time uses that zone and the form **DD.MM.YYYY HH:MM**.

## No full reload

Saving a form, including a file upload, goes through `fetch`. The tab does not reload: the navbar, page body, flashes and form token are replaced. Ordinary links still navigate as usual.

## Attack-Defense

Jeopardy stays available. Start and stop Attack-Defense from **Admin → Attack-Defense**. Only one event runs at a time. Pause does not archive it. Stop saves the dashboard by round, without team addresses, then removes the checkers, the Attack-Defense services and the teams. The saved rounds keep the names and scores, so the archive does not depend on those rows. Checkers are not stored in the archive. Only an admin can delete an archive record. The archive replays that dashboard round by round or at 1x, 2x and 4x, and lists every change of the round coefficients.

Deploy chain:

1. Upload a checker archive. The platform starts the checker only. It does not start the vulnerable service from the archive; teams run that themselves.
2. Create a service: name, port, and a checker chosen from the list of checkers that are already running. The checker path is not typed in.
3. Set each team's host.
4. The service is attached to every team host. The port comes from the service, so every team uses the same port on a different host.

One checker serves that service for every team. The flag generator issues a different flag to each team.

The service name, port and checker can be changed after the service exists. Attack, defense, lost-flag, SLA and downtime points live in the shared Attack-Defense settings, not on an individual service.

The team captain can set the host on `/attack`. The port is not edited there.

An empty host is downtime every round: the team earns no SLA and pays the downtime penalty.

### Points

Defaults:

| Event | Points |
| --- | --- |
| Attack: another team's flag was stolen | +10 to the attacker |
| Lost flag: an own flag was stolen | −10 to the victim |
| Defense: an own flag lived its whole lifetime on a working service and was not stolen | +5 |
| SLA: a round with status OK | +2 |
| Downtime: DOWN, MUMBLE, CORRUPT, or no host | −20 × number of opponents |

A dead service costs more than being robbed by every opponent. ERROR means the platform could not reach its own checker and does not change the team's score.

During a live event the admin can add or remove a team's points more than once. The parentheses are the final sum of those changes, not the last change, and the sum is not multiplied by the SLA reward. The number in front is the standing total. A team with no admin points has no parentheses.

### Preparation

**Preparation (minutes)** keeps the checkers off and the score still until the window ends. The window starts when the settings are saved. A zero duration disables it. Clear the engine pause so rounds begin when preparation ends.

### Checker

The checker answers HTTP `POST` with JSON:

```json
{"action":"put","team_id":1,"host":"10.0.1.10","port":8080,"flag":"FLAG{...}","round":3,"service":"web"}
```

`action` is `put`, `get` or `check`. The answer is `{"status":"OK|DOWN|CORRUPT|MUMBLE","message":"..."}`.

Each round the platform plants a new flag and reads it back. The platform does not run `jury/spawn.py`.

### Submitting a flag

Use `/attack`, or a request with the team token. CSRF is skipped only for `POST` and `PUT /api/v1/ad/flags` when the request carries `X-Team-Token`. The site form does not send that header; it sends the session token.

```bash
curl -s -X POST https://ctf.local/api/v1/ad/flags \
  -H 'X-Team-Token: TEAM_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '["FLAG{...}"]'
```

An own flag returns `own_flag` and the text `Cannot submit own flag`. During preparation the submit returns 403.

`/dashboard` is public unless score visibility is hidden or limited to admins. The open board polls every 3 seconds. An archive recording does not: it steps through the saved rounds, or plays them at 1x, 2x and 4x. One speed unit is that round's own length.

## Several copies of the site

One process runs the Attack-Defense clock and Docker (`AD_ENGINE=true`, the default). Extra copies set `AD_ENGINE=false` and must not receive the Docker socket. The copies share `SECRET_KEY`. `DB_MAX_OPEN` is one process's database pool, kept between 4 and 128. A request is one JSON line on stdout, without the body, query string or cookies. A successful dashboard poll is not logged.

## Test stand

`scripts/ad_bootstrap.py` creates an admin and the teams alpha, bravo and gamma. When a task directory and a checker zip are set, the script starts the service on `10.255.66.1`, `10.255.66.2` and `10.255.66.3` at one port, uploads the checker, creates the service and saves the hosts. Loopback addresses are rejected. The default site is `https://ctf.local`.

```bash
python3 scripts/ad_bootstrap.py
```

Defaults: task `/home/kali/my_AD_examples/AD1/bucket`, archive `bucket.zip`, port `18101`. Variables: `BASE`, `PREP_MINUTES`, `ADMIN_NAME`, `ADMIN_EMAIL`, `ADMIN_PASSWORD`, `TASK_DIR`, `CHECKER_ZIP`, `BASE_PORT`, `CHECKER_HOST`, `CTF_TIMEZONE`.

The script prints the credentials at the end. It does not guess the password of an admin that already exists.
