#!/usr/bin/env python3
"""Create an Attack-Defense admin, three teams, and a preparation window.

Starts the event first (it begins paused; teams exist only while it is
running), then one vulnbox per team on the same port and a different lab
address. Uploads only the checker, creates the service, and saves hosts.
Settings are saved after that, so the preparation window starts when the
stand is ready and the engine is unpaused. The platform does not start the
vulnerable container.

    python3 scripts/ad_bootstrap.py
    BASE=https://ctf.local PREP_MINUTES=10 python3 scripts/ad_bootstrap.py
    TASK_DIR=/path/to/bucket CHECKER_ZIP=/path/to/bucket.zip BASE_PORT=18101 python3 scripts/ad_bootstrap.py

CTF_TIMEZONE overrides the zone taken from /etc/localtime. The platform
rejects loopback hosts, so the default teams are published on 10.255.66.1,
10.255.66.2 and 10.255.66.3 at BASE_PORT. Those addresses are added on the
loopback interface. The checker uses the host network and dials them there.
The local HTTPS certificate is self-signed, so this client does not verify it.
"""

import html
import json
import os
import re
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timedelta, timezone
from http.cookiejar import CookieJar

BASE = os.environ.get("BASE", "https://ctf.local").rstrip("/")
LAB_PREFIX = "10.255.66."
PREP_MINUTES = os.environ.get("PREP_MINUTES", "10")
TASK_DIR = os.environ.get("TASK_DIR", "/home/kali/my_AD_examples/AD1/bucket")
CHECKER_ZIP = os.environ.get("CHECKER_ZIP", "/home/kali/my_AD_examples/AD1/bucket/bucket.zip")
BASE_PORT = int(os.environ.get("BASE_PORT", "18101"))
CHECKER_HOST = os.environ.get("CHECKER_HOST", "127.0.0.1")
SERVICE = os.environ.get("SERVICE", "").strip() or os.path.basename(os.path.normpath(TASK_DIR)) or "bucket"

ADMIN = {
    "name": os.environ.get("ADMIN_NAME", "adadmin"),
    "email": os.environ.get("ADMIN_EMAIL", "adadmin@ad.test"),
    "password": os.environ.get("ADMIN_PASSWORD", "Admintest1"),
}
TEAMS = [
    ("alpha", "alpha@ad.test", "Alpha-test1", "Alpha-team1"),
    ("bravo", "bravo@ad.test", "Bravo-test1", "Bravo-team1"),
    ("gamma", "gamma@ad.test", "Gamma-test1", "Gamma-team1"),
]


class Client:
    def __init__(self):
        self.jar = CookieJar()
        ctx = ssl._create_unverified_context()
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPSHandler(context=ctx),
            urllib.request.HTTPCookieProcessor(self.jar),
        )

    def open(self, path, data=None, timeout=60):
        body = None if data is None else urllib.parse.urlencode(data).encode()
        return self.raw(path, body, timeout)

    def raw(self, path, body, timeout=60, content_type=None):
        req = urllib.request.Request(BASE + path, data=body)
        req.add_header("Accept-Encoding", "identity")
        if content_type:
            req.add_header("Content-Type", content_type)
        try:
            res = self.opener.open(req, timeout=timeout)
        except urllib.error.HTTPError as err:
            res = err
        raw = res.read()
        return res.getcode(), res.geturl(), raw.decode("utf-8", "replace")

    def nonce(self, path):
        code, url, page = self.open(path)
        match = re.search(r'name="nonce" value="([^"]+)"', page)
        if not match:
            sys.exit("no CSRF nonce on %s (HTTP %s, landed on %s)" % (path, code, url))
        return match.group(1), page


def must(cond, message):
    if not cond:
        sys.exit(message)


def host_timezone():
    picked = os.environ.get("CTF_TIMEZONE", "").strip()
    if picked:
        return picked
    link = os.path.realpath("/etc/localtime")
    marker = "/zoneinfo/"
    if marker in link:
        return link.split(marker, 1)[1]
    return "UTC"


def setup(admin):
    guest = Client()
    _, url, page = guest.open("/setup")
    if "/setup" not in url or 'name="nonce"' not in page:
        print("setup already finished")
        return False
    nonce = re.search(r'name="nonce" value="([^"]+)"', page)
    must(nonce, "setup page has no form; is the site up?")
    _, final, body = guest.open("/setup", {
        "nonce": nonce.group(1),
        "ctf_name": "AD",
        "ctf_description": "Attack-Defense test",
        "timezone": host_timezone(),
        "name": ADMIN["name"],
        "email": ADMIN["email"],
        "password": ADMIN["password"],
    })
    must("/setup" not in final, "setup failed, still on /setup:\n" + body[:500])
    print("admin created and logged in via setup")
    return True


def login_admin():
    admin = Client()
    nonce, _ = admin.nonce("/login")
    _, final, body = admin.open("/login", {
        "nonce": nonce,
        "name": ADMIN["name"],
        "password": ADMIN["password"],
    })
    must("/login" not in final, "admin login failed:\n" + body[:400])
    return admin


def save_ad_config(admin, minutes, paused):
    nonce, page = admin.nonce("/admin/ad")
    form = {
        "nonce": nonce,
        "ad_round_seconds": "60",
        "ad_flag_lifetime_rounds": "3",
        "ad_flag_prefix": "FLAG{",
        "ad_prep_minutes": str(minutes),
        "ad_attack_reward": input_value(page, "ad_attack_reward"),
        "ad_defense_reward": input_value(page, "ad_defense_reward"),
        "ad_lost_penalty": input_value(page, "ad_lost_penalty"),
        "ad_sla_reward": input_value(page, "ad_sla_reward"),
        "ad_down_penalty": input_value(page, "ad_down_penalty"),
    }
    if paused:
        form["ad_paused"] = "on"
    _, final, body = admin.open("/admin/ad/config", form)
    must("/admin/ad" in final, "could not save AD settings:\n" + body[:400])


def configure(admin):
    # The same duration keeps the previous window. Clear it first so a new
    # event gets a full preparation period, then leave the engine running.
    minutes = int(PREP_MINUTES)
    if minutes > 0:
        save_ad_config(admin, 0, True)
    save_ad_config(admin, minutes, False)
    print("preparation window saved, engine unpaused")
    return datetime.now(timezone.utc).replace(microsecond=0)


def input_value(page, name):
    match = re.search(r'name="%s" value="([^"]*)"' % name, page)
    return html.unescape(match.group(1)) if match else ""


def textarea_value(page, name):
    match = re.search(r'<textarea[^>]*name="%s"[^>]*>(.*?)</textarea>' % name, page, re.S)
    return html.unescape(match.group(1)) if match else ""


def selected_value(page, name):
    block = re.search(r'<select[^>]*name="%s"[^>]*>(.*?)</select>' % name, page, re.S)
    if not block:
        return ""
    match = re.search(r'<option[^>]*value="([^"]*)"[^>]*selected', block.group(1))
    return match.group(1) if match else ""


def save_timezone(admin, zone):
    nonce, page = admin.nonce("/admin/config")
    _, final, body = admin.open("/admin/config", {
        "nonce": nonce,
        "ctf_name": input_value(page, "ctf_name"),
        "ctf_description": textarea_value(page, "ctf_description"),
        "timezone": zone,
        "challenge_visibility": selected_value(page, "challenge_visibility"),
        "score_visibility": selected_value(page, "score_visibility"),
        "account_visibility": selected_value(page, "account_visibility"),
        "registration_visibility": selected_value(page, "registration_visibility"),
        "max_team_size": input_value(page, "max_team_size"),
    })
    must("/admin/config" in final and "Unknown timezone" not in body, "could not save timezone:\n" + body[:400])
    print("timezone %s" % zone)


def team_page(final):
    return "/teams/" in final and "/teams/new" not in final and "/teams/join" not in final


def create_team(admin, user, email, user_password, team_password):
    player = Client()
    _, url, page = player.open("/register")
    if "/register" in url:
        nonce = re.search(r'name="nonce" value="([^"]+)"', page).group(1)
        _, final, _ = player.open("/register", {
            "nonce": nonce,
            "name": user,
            "email": email,
            "password": user_password,
        })
        if "/register" in final:
            player = Client()
            nonce, _ = player.nonce("/login")
            _, final, body = player.open("/login", {
                "nonce": nonce,
                "name": user,
                "password": user_password,
            })
            must("/login" not in final, "login %s failed:\n%s" % (user, body[:400]))
    nonce, _ = player.nonce("/teams/new")
    _, final, body = player.open("/teams/new", {
        "nonce": nonce,
        "name": user,
        "password": team_password,
    })
    if not team_page(final):
        # A stopped event keeps the name. The archive already stored it, so the
        # closed row can be removed and the name used for this event.
        must("already taken" in body, "team %s was not created:\n%s" % (user, body[:400]))
        _, _, listing = player.open("/teams")
        found = re.search(r'href="/teams/(\d+)">%s</a>' % re.escape(user), listing)
        must(found, "team %s is taken, but it is not on /teams" % user)
        nonce, _ = player.nonce("/teams/join")
        _, final, body = player.open("/teams/join", {
            "nonce": nonce,
            "name": user,
            "password": team_password,
        })
        if not team_page(final):
            must("That team is closed" in body, "team %s was not created:\n%s" % (user, body[:400]))
            team_id = found.group(1)
            nonce, _ = admin.nonce("/admin/teams/" + team_id)
            _, gone, _ = admin.open("/admin/teams/%s/delete" % team_id, {"nonce": nonce})
            must("/admin/teams" in gone, "could not remove closed team %s" % user)
            nonce, _ = player.nonce("/teams/new")
            _, final, body = player.open("/teams/new", {
                "nonce": nonce,
                "name": user,
                "password": team_password,
            })
            must(team_page(final), "team %s was not created:\n%s" % (user, body[:400]))
            print("closed team %s removed" % user)
    print("team %s ready" % user)


def team_addr(index):
    host = CHECKER_HOST.strip()
    # 127.0.0.1 used to mean "give each team its own loopback alias".
    # The platform now rejects every loopback host, so the lab uses 10.255.66.0/24.
    if host in ("", "127.0.0.1"):
        return "%s%d" % (LAB_PREFIX, index + 1)
    if host.startswith("127.") or host.lower() in ("localhost", "::1"):
        sys.exit("CHECKER_HOST %s is loopback; the platform will not send the checker there" % host)
    return host


def ensure_addr(host):
    """Publish ports on a private address that is present on this machine."""
    if not host.startswith(LAB_PREFIX):
        return
    probe = subprocess.run(["ip", "-o", "-4", "addr", "show", "dev", "lo"], capture_output=True, text=True)
    if re.search(r"\b%s/" % re.escape(host), probe.stdout or ""):
        return
    cmd = ["ip", "addr", "add", "%s/32" % host, "dev", "lo"]
    proc = subprocess.run(cmd, capture_output=True, text=True)
    if proc.returncode != 0 and "File exists" not in (proc.stderr or ""):
        proc = subprocess.run(["sudo", "-n", *cmd], capture_output=True, text=True)
    if proc.returncode != 0 and "File exists" not in (proc.stderr or ""):
        sys.exit("could not add %s on lo (checkers cannot use 127.0.0.0/8):\n%s" % (host, (proc.stderr or proc.stdout or "").strip()))
    print("lab address %s/32 on lo" % host)


def task_publish():
    """Service name, the port inside the image, and named data volumes.

    The published host port in the task file is ignored. Apache in the bucket
    image listens on 8080, not 80, after the last task update.
    """
    global SERVICE
    text = ""
    for name in ("docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"):
        path = os.path.join(TASK_DIR, name)
        if os.path.isfile(path):
            text = open(path, encoding="utf-8").read()
            break
    if not os.environ.get("SERVICE", "").strip():
        match = re.search(r"(?m)^  ([A-Za-z0-9_.-]+):\s*$", text)
        if match:
            SERVICE = match.group(1)
    picked = os.environ.get("CONTAINER_PORT", "").strip()
    if picked:
        inner = int(picked)
    else:
        match = re.search(r'(?m)^\s*-\s*["\']?(?:[0-9.]+:)?\d+:(\d+)', text)
        inner = int(match.group(1)) if match else 80
    volumes = []
    for src, dst in re.findall(r"(?m)^\s*-\s*([A-Za-z][A-Za-z0-9_.-]*):(\S+)", text):
        dst = dst.split(":", 1)[0]
        if (src, dst) not in volumes:
            volumes.append((src, dst))
    return inner, volumes


def start_vulnbox(team, index, inner, volumes):
    host = team_addr(index)
    ensure_addr(host)
    body = (
        "services:\n"
        "  %s:\n"
        "    image: adtest-%s\n"
        "    build: .\n"
        "    ports:\n"
        '      - "%s:%d:%d"\n'
        "    restart: unless-stopped\n"
    ) % (SERVICE, SERVICE, host, BASE_PORT, inner)
    if volumes:
        body += "    volumes:\n"
        for src, dst in volumes:
            body += "      - %s:%s\n" % (src, dst)
        body += "volumes:\n"
        for src, _ in volumes:
            body += "  %s:\n" % src
    handle = tempfile.NamedTemporaryFile("w", suffix=".yml", delete=False)
    handle.write(body)
    handle.close()
    cmd = [
        "docker", "compose",
        "-p", "%s-%s" % (SERVICE, team),
        "--project-directory", TASK_DIR,
        "-f", handle.name,
        "up", "-d", "--build",
    ]
    print("starting %s-%s on %s:%d -> %d" % (SERVICE, team, host, BASE_PORT, inner))
    # Drop the previous database. A fresh checker state cannot log into leftover accounts.
    subprocess.run(cmd[:-3] + ["down", "-v"], text=True)
    proc = subprocess.run(cmd, text=True)
    os.unlink(handle.name)
    must(proc.returncode == 0, "docker compose failed for %s" % team)


def upload_checker(admin):
    nonce, _ = admin.nonce("/admin/ad")
    boundary = "----adbootstrap7f3a1"
    filename = os.path.basename(CHECKER_ZIP)
    with open(CHECKER_ZIP, "rb") as fh:
        payload = fh.read()
    body = b"".join([
        ("--%s\r\nContent-Disposition: form-data; name=\"nonce\"\r\n\r\n%s\r\n" % (boundary, nonce)).encode(),
        ("--%s\r\nContent-Disposition: form-data; name=\"archive\"; filename=\"%s\"\r\nContent-Type: application/zip\r\n\r\n" % (boundary, filename)).encode(),
        payload,
        ("\r\n--%s--\r\n" % boundary).encode(),
    ])
    _, final, page = admin.raw(
        "/admin/ad/upload", body, timeout=180,
        content_type="multipart/form-data; boundary=" + boundary,
    )
    must("/admin/ad" in final, "checker upload failed:\n" + page[:500])
    print("checker archive uploaded")


def checker_state_path():
    picked = os.environ.get("CHECKER_STATE", "").strip()
    if not picked:
        try:
            text = open(os.path.join(TASK_DIR, "checker", "Dockerfile"), encoding="utf-8").read()
        except OSError:
            text = ""
        match = re.search(r"(?m)^ENV\s+STATE_PATH=(\S+)", text)
        picked = match.group(1) if match else "/var/lib/checker/%s.json" % SERVICE
    if not re.fullmatch(r"/var/lib/checker/[A-Za-z0-9_.-]+", picked):
        sys.exit("checker state path is not under /var/lib/checker: %s" % picked)
    return picked


def reset_checker_state():
    """Drop accounts remembered by a previous stand. A fresh vulnbox has none of them."""
    names = subprocess.check_output(["docker", "ps", "--format", "{{.Names}}"], text=True).split()
    checkers = [name for name in names if "-checker-" in name or "_checker_" in name]
    must(checkers, "checker container is not running")
    state = checker_state_path()
    for name in checkers:
        proc = subprocess.run(
            ["docker", "exec", name, "sh", "-c", "printf '%s\\n' '{\"teams\":{}}' > " + state],
            text=True,
        )
        must(proc.returncode == 0, "could not reset checker state in %s" % name)
        print("checker state reset in %s (%s)" % (name, state))


def wait_checker(admin):
    last = ""
    for _ in range(180):
        _, url, page = admin.open("/admin/deploy/status")
        if "/login" in url:
            sys.exit("lost admin session while waiting for the checker")
        try:
            data = json.loads(page)["data"].get("checkers") or []
        except (json.JSONDecodeError, KeyError, TypeError):
            time.sleep(2)
            continue
        if not data:
            time.sleep(2)
            continue
        row = data[-1]
        last = row.get("status", "")
        if last == "running":
            print("checker is running")
            return
        if last == "failed":
            sys.exit("checker deploy failed:\n" + (row.get("log") or "")[-1500:])
        time.sleep(2)
    sys.exit("checker did not become running (last status %s)" % last)


def create_service(admin):
    nonce, page = admin.nonce("/admin/ad")
    if re.search(r'name="name" value="%s"' % re.escape(SERVICE), page):
        print("service %s already exists" % SERVICE)
        return
    found = re.findall(
        r'data-checker-id="(\d+)" data-checker-name="([^"]*)" data-checker-status="([^"]*)"',
        page,
    )
    running = [row for row in found if row[2] == "running"]
    must(running, "no running checker on the AD page")
    _, final, body = admin.open("/admin/ad/services", {
        "nonce": nonce,
        "name": SERVICE,
        "port": str(BASE_PORT),
        "checker_id": running[-1][0],
    })
    must("/admin/ad" in final and ('value="%s"' % SERVICE) in body, "could not create service:\n" + body[:500])
    print("service %s port %d checker %s" % (SERVICE, BASE_PORT, running[-1][0]))


def assign_hosts(admin):
    nonce, page = admin.nonce("/admin/ad")
    found = re.findall(r'name="host_(\d+)" data-team="([^"]*)"', page)
    must(found, "no team host rows on the AD page")
    order = {name: i for i, (name, *_) in enumerate(TEAMS)}
    form = {"nonce": nonce}
    used = []
    for inst, team in found:
        team = html.unescape(team).strip()
        if team not in order:
            continue
        host = team_addr(order[team])
        form["host_" + inst] = host
        used.append((team, host))
    must(used, "none of the AD teams were on the host form")
    _, final, body = admin.open("/admin/ad/hosts", form)
    must("/admin/ad" in final, "could not save hosts:\n" + body[:400])
    for team, host in used:
        print("host %s -> %s:%d" % (team, host, BASE_PORT))


def start_ad(admin):
    nonce, page = admin.nonce("/admin/ad")
    if 'action="/admin/ad/stop"' in page:
        print("AD already running")
        return False
    _, final, body = admin.open("/admin/ad/start", {"nonce": nonce})
    must("/admin/ad" in final or "/archive" in final, "could not start AD:\n" + body[:400])
    print("AD started")
    return True


def main():
    fresh = setup(ADMIN)
    admin = login_admin()
    # Start before creating teams: a team can be opened only during an event,
    # and starting one closes teams left over from the previous event.
    started = start_ad(admin)
    for user, email, user_password, team_password in TEAMS:
        create_team(admin, user, email, user_password, team_password)
    save_timezone(admin, host_timezone())
    launched = False
    if os.path.isdir(TASK_DIR) and os.path.isfile(CHECKER_ZIP):
        inner, volumes = task_publish()
        for i, (team, *_) in enumerate(TEAMS):
            start_vulnbox(team, i, inner, volumes)
        upload_checker(admin)
        wait_checker(admin)
        reset_checker_state()
        create_service(admin)
        assign_hosts(admin)
        launched = True
    else:
        print("task dir or checker zip is missing, skipped service launch")
    window = configure(admin) if fresh or started else None
    print()
    print("Admin")
    print("  url       %s/login" % BASE)
    print("  username  %s" % ADMIN["name"])
    print("  email     %s" % ADMIN["email"])
    print("  password  %s" % ADMIN["password"])
    print("Teams")
    for user, email, user_password, team_password in TEAMS:
        print("  %s" % user)
        print("    user      %s / %s" % (user, user_password))
        print("    email     %s" % email)
        print("    team      %s / %s" % (user, team_password))
    print("Timezone    %s" % host_timezone())
    if window:
        end = window + timedelta(minutes=int(PREP_MINUTES))
        print("Preparation")
        print("  start     %s" % window.strftime("%Y-%m-%d %H:%M:%S UTC"))
        print("  minutes   %s" % PREP_MINUTES)
        print("  checkers  %s" % end.strftime("%Y-%m-%d %H:%M:%S UTC"))
    if launched:
        print(SERVICE)
        print("  task      %s" % TASK_DIR)
        print("  checker   %s" % CHECKER_ZIP)
        for i, (team, *_) in enumerate(TEAMS):
            print("  %-8s  %s:%d" % (team, team_addr(i), BASE_PORT))


if __name__ == "__main__":
    main()
