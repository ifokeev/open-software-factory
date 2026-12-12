import type {
  Env,
  Manifest,
  ManifestRoute,
  NormalizedGitHubEvent,
  WorkflowDispatchInputs,
} from "./types.js";

interface RawWebhookPayload {
  action?: string;
  repository?: {
    full_name?: string;
  };
  sender?: {
    id?: number;
  };
  label?: {
    name?: string;
  };
  issue?: {
    number?: number;
  };
  comment?: {
    user?: {
      id?: number;
    };
  };
  pull_request?: {
    number?: number;
    head?: {
      repo?: {
        full_name?: string;
        fork?: boolean;
      };
    };
  };
  review?: {
    user?: {
      id?: number;
    };
  };
}

export function normalizeGitHubWebhook(
  eventHeader: string | null,
  deliveryId: string | null,
  payload: unknown,
): NormalizedGitHubEvent | null {
  if (!eventHeader || !deliveryId || !payload || typeof payload !== "object") {
    return null;
  }

  const body = payload as RawWebhookPayload;
  const repo = body.repository?.full_name;
  const senderId = body.sender?.id;
  if (!repo || typeof senderId !== "number" || senderId <= 0) {
    return null;
  }

  switch (eventHeader) {
    case "issues": {
      if (body.action !== "labeled" || typeof body.issue?.number !== "number") {
        return null;
      }
      return {
        deliveryId,
        repo,
        event: "issue_labeled",
        label: body.label?.name ?? "",
        itemNumber: body.issue.number,
        actorId: senderId,
        isExternalFork: false,
      };
    }

    case "issue_comment": {
      if (body.action !== "created" || typeof body.issue?.number !== "number") {
        return null;
      }
      const actorId = typeof body.comment?.user?.id === "number" ? body.comment.user.id : senderId;
      return {
        deliveryId,
        repo,
        event: "issue_comment_created",
        itemNumber: body.issue.number,
        actorId,
        isExternalFork: false,
      };
    }

    case "pull_request_review": {
      if (body.action !== "submitted" || typeof body.pull_request?.number !== "number") {
        return null;
      }
      const headRepo = body.pull_request.head?.repo;
      const isExternalFork =
        headRepo?.fork === true ||
        (typeof headRepo?.full_name === "string" &&
          headRepo.full_name.toLowerCase() !== repo.toLowerCase());
      const actorId = typeof body.review?.user?.id === "number" ? body.review.user.id : senderId;
      return {
        deliveryId,
        repo,
        event: "pr_review_submitted",
        itemNumber: body.pull_request.number,
        actorId,
        isExternalFork,
      };
    }

    case "push": {
      return {
        deliveryId,
        repo,
        event: "push",
        itemNumber: 0,
        actorId: senderId,
        isExternalFork: false,
      };
    }

    default:
      return null;
  }
}

export function matchRoutes(manifest: Manifest, ev: NormalizedGitHubEvent): ManifestRoute[] {
  return manifest.routes.filter((route) => {
    if (route.repo !== ev.repo) return false;
    if (route.event !== ev.event) return false;
    if (route.label && route.label !== (ev.label ?? "")) return false;
    return true;
  });
}

export async function dispatchWorkflow(
  env: Pick<Env, "CONTROL_REPO" | "GITHUB_DISPATCH_TOKEN" | "GITHUB_API_URL">,
  inputs: WorkflowDispatchInputs,
  fetchImpl: typeof fetch = fetch,
): Promise<void> {
  const apiBase = (env.GITHUB_API_URL || "https://api.github.com").replace(/\/+$/, "");
  const [owner, repoName] = env.CONTROL_REPO.split("/");
  if (!owner || !repoName) {
    throw new Error(`Invalid CONTROL_REPO "${env.CONTROL_REPO}"`);
  }

  const url = `${apiBase}/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repoName)}/actions/workflows/factory-dispatch.yml/dispatches`;
  const resp = await fetchImpl(url, {
    method: "POST",
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: `Bearer ${env.GITHUB_DISPATCH_TOKEN}`,
      "Content-Type": "application/json",
      "User-Agent": "open-software-factory-ingress/0.1",
      "X-GitHub-Api-Version": "2022-11-28",
    },
    body: JSON.stringify({
      ref: "main",
      inputs,
    }),
  });

  if (!resp.ok) {
    const errText = await resp.text().catch(() => "");
    throw new Error(`GitHub workflow_dispatch failed (${resp.status}): ${errText}`);
  }
}
