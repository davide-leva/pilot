"""Run inside the disposable test container through test_backup.py."""
import json
import os
import time
from urllib.request import Request, urlopen
from urllib.error import HTTPError

password = os.environ["PILOT_ADMIN_PASSWORD"]
phrase = "testing backup passphrase"
token = ""


def api(path, body=None, code=200):
    data = body if isinstance(body, bytes) else json.dumps(body).encode() if body else None
    req = Request("http://127.0.0.1:8090/api/" + path, data=data,
                  headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"})
    try:
        response = urlopen(req, timeout=60)
    except HTTPError as e:
        response = e
    with response:
        assert response.status == code, (path, response.status, response.read(200))
        if response.headers["Content-Type"] == "application/octet-stream":
            return response.read()
        return json.load(response)


api("backups", code=401)
login = dict(username="admin", password=password)
token = api("login", login)["token"]
params = dict(password=password, passphrase=phrase)
api("backups/create", dict(params, password="wrong"), 403)
name = api("backups/create", params)["name"]
params["name"] = name
blob = api("backups/" + name)
assert blob.startswith(b"PilotBackup")
api("backups/upload", blob[:-1], 400)
api("backups/delete", dict(params, confirm=name))
assert not api("backups")
assert api("backups/upload", blob)["name"] == name
api("backups/verify", dict(params, passphrase="wrong passphrase"), 400)
assert api("backups/verify", params)["schema"] > 0
api("backups/restore", params, 400)
job = api("backups/restore", dict(params, confirm="RIPRISTINA"))["job"]
for _ in range(90):
    time.sleep(1)
    try:
        status = api("restore-status/" + job)["status"]
    except OSError:
        continue
    if status != "pending":
        assert status == "done", status
        break
else:
    raise RuntimeError("Restore timed out")
api("backups", code=401)
token = api("login", login)["token"]
copies = [item["name"] for item in api("backups") if item["name"].startswith("auto-")]
assert len(copies) == 1
assert api("backups/verify", dict(params, name=copies[0]))["schema"] > 0
