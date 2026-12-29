"""Read-only delivery checks. Run from a trusted checkout, never a proposed PR."""
import argparse
import base64
import hashlib
import json
import re
import subprocess

REPO = "repos/mirzawho/paas-engine"
REPOSITORY = 1514228696
WORKFLOW = 471318349
WORKFLOW_PATH = ".github/workflows/ci.yml"
# Update only after independent review of the validation commands and action pins.
WORKFLOW_DIGEST = "aa77ff902b79610dbad17c6e5f8bb0294c26c1a916e2690476834a3dff89d16b"
APP = 15368
JOB = "Validate product files"
STEPS = ("Run actions/checkout@", "Run actions/setup-python@", "Run actions/setup-go@",
         "Validate the proposed revision")


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def api(path, *flags):
    return json.loads(subprocess.check_output(["gh", "api", f"{REPO}/{path}", *flags], timeout=45))


def history(path, field):
    pages = api(path, "--paginate", "--slurp")
    records = [item for page in pages for item in page[field]]
    require(pages and all(page["total_count"] == len(records) for page in pages)
            and len({item["id"] for item in records}) == len(records),
            f"incomplete or ambiguous {field}")
    return records


def only(page, field):
    require(page["total_count"] == len(page[field]) == 1, f"missing or ambiguous {field}")
    return page[field][0]


def current_run(pr):
    head = pr["head"]["sha"]
    runs = history(f"actions/workflows/{WORKFLOW}/runs?head_sha={head}&event=pull_request&per_page=100",
                   "workflow_runs")
    candidates = [r for r in runs if any(item["number"] == pr["number"] for item in r["pull_requests"])]
    require(candidates, "missing PR workflow run")
    # A rerun keeps its run number and advances the attempt. Never fall back to an older success.
    latest = max(r["run_number"] for r in candidates)
    matches = [r for r in candidates if r["run_number"] == latest]
    require(len(matches) == 1, "ambiguous latest workflow run")
    return matches[0]


def verify_workflow(file):
    require(file["type"] == "file" and file["encoding"] == "base64", "invalid workflow file")
    contents = base64.b64decode(file["content"])
    require(hashlib.sha256(contents).hexdigest() == WORKFLOW_DIGEST, "unreviewed workflow definition")


def verify_ci(pr, run, checks, jobs):
    head = pr["head"]["sha"]
    require(run["workflow_id"] == WORKFLOW and run["event"] == "pull_request"
            and run["path"] == WORKFLOW_PATH and run["head_sha"] == head
            and run["repository"]["id"] == run["head_repository"]["id"] == REPOSITORY
            and run["head_branch"] == pr["head"]["ref"]
            and [p["number"] for p in run["pull_requests"]] == [pr["number"]], "unexpected run")
    recorded = run["pull_requests"][0]
    require(recorded["base"]["ref"] == "main" and recorded["base"]["sha"] == pr["base"]["sha"]
            and recorded["head"]["sha"] == head, "stale run base or head")
    job = only(jobs, "jobs")
    matches = [c for c in checks if c["name"] == JOB and c["url"] == job["check_run_url"]]
    require(len(matches) == 1, "missing or ambiguous required check")
    check = matches[0]
    require(check["head_sha"] == job["head_sha"] == head
            and check["app"]["id"] == APP and check["app"]["slug"] == "github-actions"
            and job["name"] == JOB and job["run_id"] == run["id"]
            and job["run_attempt"] == run["run_attempt"]
            and check["check_suite"]["id"] == run["check_suite_id"]
            and check["details_url"] == f"{run['html_url']}/job/{job['id']}", "unexpected check")
    for result in (run, job, check):
        require(result["status"] == "completed" and result["conclusion"] == "success",
                "validation did not pass")
    for prefix in STEPS:
        steps = [s for s in job["steps"] if s["name"].startswith(prefix)]
        require(len(steps) == 1 and steps[0]["status"] == "completed"
                and steps[0]["conclusion"] == "success", f"missing or failed step {prefix}")


def verify_pr(pr, number, base, head):
    require(pr["number"] == number and pr["state"] == "open" and not pr["draft"]
            and not pr["merged"] and pr["mergeable"] is True and pr["mergeable_state"] == "clean",
            "PR is not ready to merge")
    require(pr["base"]["ref"] == "main" and pr["head"]["ref"] != "main"
            and pr["base"]["repo"]["id"] == pr["head"]["repo"]["id"] == REPOSITORY
            and pr["base"]["sha"] == base and pr["head"]["sha"] == head, "wrong repository or revision")


def verify_protection(rules):
    checks = rules["required_status_checks"]
    reviews = rules["required_pull_request_reviews"]
    require(checks["strict"] and checks["checks"] == [{"context": JOB, "app_id": APP}]
            and rules["enforce_admins"]["enabled"] and not rules["allow_force_pushes"]["enabled"]
            and not rules["allow_deletions"]["enabled"]
            and not any((reviews.get("bypass_pull_request_allowances") or {}).values()),
            "unexpected branch protection")


def check_pr(number, base, head):
    pr = api(f"pulls/{number}")
    verify_pr(pr, number, base, head)
    verify_workflow(api(f"contents/{WORKFLOW_PATH}?ref={head}"))
    run = current_run(pr)
    checks = history(f"commits/{head}/check-runs?filter=all&per_page=100", "check_runs")
    jobs = api(f"actions/runs/{run['id']}/attempts/{run['run_attempt']}/jobs?per_page=100")
    verify_ci(pr, run, checks, jobs)
    verify_protection(api("branches/main/protection"))
    query = ('{repository(owner:"mirzawho",name:"paas-engine"){pullRequest(number:%d)'
             '{reviewDecision reviewThreads(first:100){totalCount nodes{isResolved}}}}}' % number)
    response = json.loads(subprocess.check_output(["gh", "api", "graphql", "-f", "query=" + query],
                                                  timeout=45))
    review = response["data"]["repository"]["pullRequest"]
    threads = review["reviewThreads"]
    require(not response.get("errors") and review["reviewDecision"] in (None, "APPROVED")
            and threads["totalCount"] == len(threads["nodes"])
            and all(t["isResolved"] for t in threads["nodes"]), "incomplete or unresolved review")
    main = api("branches/main")
    require(main["protected"] and main["commit"]["sha"] == base, "stale or unprotected main")
    latest = current_run(pr)
    require((latest["id"], latest["run_attempt"]) == (run["id"], run["run_attempt"])
            and latest["status"] == "completed" and latest["conclusion"] == "success",
            "workflow changed during verification")
    verify_pr(api(f"pulls/{number}"), number, base, head)
    print(f"PR {number} base {base} head {head} workflow {WORKFLOW} run {run['id']} "
          f"attempt {run['run_attempt']} passed remote checks only")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("pr", type=int)
    parser.add_argument("base")
    parser.add_argument("head")
    args = parser.parse_args()
    try:
        require(args.pr > 0 and all(re.fullmatch("[0-9a-f]{64}", sha)
                                    for sha in (args.base, args.head)), "use full repository hashes")
        check_pr(args.pr, args.base, args.head)
    except (ValueError, KeyError, TypeError, subprocess.SubprocessError, OSError) as exc:
        raise SystemExit(f"Remote check failed: {exc}") from exc
