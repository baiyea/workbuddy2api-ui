"""Promote a verified image pair via a single, CI-checked Compose PR."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time

from release import update_compose


def verified_compose(original, stamp, digest):
    updated = update_compose(original, stamp, require_newer=True)
    if hashlib.sha256(updated.encode()).hexdigest() != digest:
        raise ValueError("Compose differs from the file verified by the publishing job")
    return updated


def api(path, method="GET", body=None, *, checks=False):
    args = ["gh", "api", "--method", method, f"repos/{os.environ['GITHUB_REPOSITORY']}/{path}"]
    if body is not None:
        args.extend(["--input", "-"])
    env = os.environ.copy()
    if checks:
        env["GH_TOKEN"] = env["GITHUB_TOKEN"]
    return json.loads(subprocess.check_output(
        args, input=json.dumps(body).encode() if body is not None else None, env=env))


def propose(base, stamp, content):
    branch = f"automation/compose-{stamp}"
    title = f"release: pin Aliyun core and webui images to {stamp}"
    owner = os.environ["GITHUB_REPOSITORY_OWNER"]
    prs = api(f"pulls?state=all&base=main&head={owner}:{branch}")
    if len(prs) > 1:
        raise RuntimeError("Ambiguous Compose pull requests")
    if not (prs and prs[0]["merged_at"]) and api("git/ref/heads/main")["object"]["sha"] != base:
        raise RuntimeError("main has advanced since the image build. Review the saved Compose manually.")

    # Build a tree from the exact source commit, changing just one blob.
    tree = api("git/trees", "POST", {
        "base_tree": api(f"git/commits/{base}")["tree"]["sha"],
        "tree": [{"path": "docker-compose.yml", "mode": "100644", "type": "blob", "content": content}],
    })["sha"]
    if prs:
        head = prs[0]["head"]["sha"]
    else:
        ref = f"refs/heads/{branch}"
        refs = api(f"git/matching-refs/heads/{branch}")
        head = next((r["object"]["sha"] for r in refs if r["ref"] == ref), None)
        if not head:
            head = api("git/commits", "POST", {"message": title, "tree": tree, "parents": [base]})["sha"]
            api("git/refs", "POST", {"ref": ref, "sha": head})

    # A retry may find an existing branch or PR. Never overwrite or adopt other changes.
    commit = api(f"git/commits/{head}")
    if commit["tree"]["sha"] != tree or [p["sha"] for p in commit["parents"]] != [base]:
        raise RuntimeError("Compose branch differs from the verified change")
    run = f"{os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}/actions/runs/{os.environ['GITHUB_RUN_ID']}"
    pr = prs[0] if prs else api("pulls", "POST", {
        "head": branch, "base": "main", "title": title,
        "body": f"更新两行生产镜像标签。源码 `{base}`，时间戳 `{stamp}`。"
                f"双镜像隔离验收、推送和回拉校验见 [发布记录]({run})。"
                "回退需同时还原两行标签。部署另行执行。",
    })
    if pr["head"]["sha"] != head or pr["head"]["repo"]["full_name"] != os.environ["GITHUB_REPOSITORY"]:
        raise RuntimeError("Unexpected PR head")
    return pr


def merge_after_checks(number, head, base):
    for _ in range(90):
        checks = api(f"commits/{head}/check-runs?check_name=CI%20gate&filter=latest", checks=True)
        gates = [c for c in checks["check_runs"] if c["app"]["slug"] == "github-actions"
                 and c["name"] == "CI gate" and c["head_sha"] == head]
        if gates and all(c["status"] == "completed" for c in gates):
            if any(c["conclusion"] != "success" for c in gates):
                raise RuntimeError(f"PR #{number} did not pass CI gate")
            break
        time.sleep(30)
    else:
        raise TimeoutError(f"PR #{number} did not receive CI gate within 45 minutes")

    path = f"pulls/{number}"
    pr = api(path)
    if (pr["state"] != "open" or pr.get("draft") or pr["head"]["sha"] != head
            or pr["base"]["ref"] != "main" or pr["base"]["sha"] != base):
        raise RuntimeError("PR or main changed while waiting for CI")
    result = api(f"{path}/merge", "PUT", {"sha": head, "merge_method": "squash"})
    if not result["merged"]:
        raise RuntimeError(result["message"])
    return result["sha"]


def main():
    base = os.environ["GITHUB_SHA"]
    stamp = os.environ["IMAGE_STAMP"]
    content = verified_compose(Path("docker-compose.yml").read_text(encoding="utf-8"),
                               stamp, os.environ["COMPOSE_SHA256"])
    pr = propose(base, stamp, content)
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as summary:
        print(pr["html_url"], flush=True)
        print(f"[Compose PR #{pr['number']}]({pr['html_url']})", file=summary, flush=True)
        if pr["merged_at"]:
            return
        if pr["state"] != "open":
            raise RuntimeError("Compose PR was closed without merging")
        merged = merge_after_checks(pr["number"], pr["head"]["sha"], base)
        print(f"Squash merged as `{merged}`.", file=summary)


if __name__ == "__main__":
    main()
