package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ifokeev/open-software-factory/internal/artifacts"
	"github.com/ifokeev/open-software-factory/internal/githubapp"
	"github.com/ifokeev/open-software-factory/internal/harness"
	"github.com/ifokeev/open-software-factory/internal/policy"
	"github.com/ifokeev/open-software-factory/internal/receipt"
	"github.com/ifokeev/open-software-factory/internal/secrets"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/state"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--agent-exec" {
		if err := runAgentExec(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "osf-run --agent-exec: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if err := runBroker(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "osf-run: %v\n", err)
		os.Exit(1)
	}
}

// runAgentExec is invoked strictly via `sudo -n -u osf-agent /usr/local/bin/osf-run --agent-exec --env-file <path> -- <cmd> [args...]`.
// It reads the scrubbed env file, immediately removes it, and execs the target command directly.
func runAgentExec(args []string) error {
	var envFile string
	cmdIdx := -1
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--env-file":
			if i+1 >= len(args) {
				return fmt.Errorf("--env-file requires a path")
			}
			envFile = args[i+1]
			i++
		case "--":
			cmdIdx = i + 1
			i = len(args)
		default:
			return fmt.Errorf("unexpected argument %q before '--'", args[i])
		}
	}
	if envFile == "" || cmdIdx < 0 || cmdIdx >= len(args) {
		return fmt.Errorf("usage: osf-run --agent-exec --env-file <path> -- <cmd> [args...]")
	}

	raw, err := os.ReadFile(envFile)
	_ = os.Remove(envFile) // burn immediately even if parsing fails
	if err != nil {
		return fmt.Errorf("read env file: %w", err)
	}

	var childEnv []string
	if err := json.Unmarshal(raw, &childEnv); err != nil {
		return fmt.Errorf("parse env file: %w", err)
	}
	// Defense-in-depth: scrub master credentials a second time inside the child helper.
	childEnv = policy.ScrubMasterEnv(childEnv, nil)

	binName := args[cmdIdx]
	binPath, err := exec.LookPath(binName)
	if err != nil {
		return fmt.Errorf("resolve binary %q: %w", binName, err)
	}
	return syscall.Exec(binPath, args[cmdIdx:], childEnv)
}

func runBroker(args []string) error {
	fs := flag.NewFlagSet("osf-run", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", ".", "Path to factory repository root")
	automationID := fs.String("automation", "", "Automation ID (from automations/<id>.md)")
	repo := fs.String("repo", "", "Target repository (owner/name)")
	actorID := fs.Int64("actor-id", 0, "Numeric GitHub actor ID authorizing this run")
	issueNum := fs.Int("issue", 0, "Optional GitHub issue or PR number")
	triggerType := fs.String("trigger-type", "manual", "Trigger type: manual | webhook | cron")
	webhookSource := fs.String("webhook-source", "", "Webhook source ID when trigger-type=webhook")
	eventName := fs.String("event", "", "Webhook event name when trigger-type=webhook")
	labelName := fs.String("label", "", "Optional label filter when trigger-type=webhook (github provider)")
	externalID := fs.String("external-id", "", "Optional bounded external reference ID when trigger-type=webhook")
	deliveryID := fs.String("delivery-id", "", "Optional webhook/dispatch correlation ID")
	workdir := fs.String("workdir", "", "Target repository working directory (auto-cloned when --clone-and-pr is set)")
	policyFile := fs.String("policy-file", "", "Path to immutable runner-policy.yaml (auto-checked at /etc/osf/runner-policy.yaml when present)")
	agentUser := fs.String("agent-user", "", "Unprivileged OS user to drop privileges to (e.g. osf-agent)")
	agentAuthDir := fs.String("agent-auth-dir", "", "Directory holding persistent isolated harness auth files (e.g. .codex/auth.json)")
	promptFile := fs.String("prompt-file", "", "Optional file appending extra verified issue/event context to the automation prompt")
	githubAPIURL := fs.String("github-api-url", githubapp.DefaultAPIBaseURL, "GitHub REST API base URL")
	githubGitURL := fs.String("github-git-url", "https://github.com", "GitHub Git base URL")
	cloneAndPR := fs.Bool("clone-and-pr", false, "Mint single-repo App token, re-verify event via GitHub API, clone target repo, push factory/* branch, and open Draft PR")
	verifyCommitSig := fs.Bool("verify-commit-sig", false, "Verify git commit signature on --factory-dir HEAD before running")
	allowedSignersFile := fs.String("allowed-signers-file", "", "Optional SSH allowedSignersFile for git verify-commit")
	stepSummaryFile := fs.String("step-summary-file", os.Getenv("GITHUB_STEP_SUMMARY"), "Path to write Markdown run summary")
	receiptFile := fs.String("receipt-file", "", "Optional path to write JSON execution receipt")
	stateDir := fs.String("state-dir", "", "Optional local directory for Tier 3 cross-run state storage (defaults to orphan Git branch)")
	statePush := fs.Bool("state-push", false, "Push updated orphan state branch (e.g. osf-state) to origin after persistence")
	artifactStoreOverride := fs.String("artifact-store", "", "Optional artifact store ID override from artifacts/<id>.yaml")
	probeState := fs.Bool("probe-state", false, "With --dry-run, verify artifact store policy, resolve temp read credentials, and print cursor/artifact summary")
	receiptCallbackURL := fs.String("receipt-callback-url", os.Getenv("OSF_RECEIPT_CALLBACK_URL"), "Optional Cloudflare Ingress /callbacks/receipt URL for signed run telemetry")
	dryRun := fs.Bool("dry-run", false, "Validate spec, check policy, and print execution plan without launching coding CLI")
	showVersion := fs.Bool("version", false, "Print version")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *showVersion {
		fmt.Printf("osf-run %s (%s)\n", version, spec.SchemaVersion)
		return nil
	}
	if *automationID == "" || *repo == "" || *actorID <= 0 {
		return fmt.Errorf("--automation, --repo, and positive --actor-id are required")
	}

	ctx := context.Background()
	gitBroker := &githubapp.GitBroker{}

	if *verifyCommitSig {
		if err := gitBroker.VerifyCommitSignature(ctx, *factoryDir, *allowedSignersFile); err != nil {
			return err
		}
	}

	tree, err := spec.ValidateDir(*factoryDir)
	if err != nil {
		return fmt.Errorf("spec validation failed: %w", err)
	}

	plan, err := spec.ResolveDispatch(tree, spec.DispatchRequest{
		AutomationID:  *automationID,
		Repo:          *repo,
		TriggerType:   *triggerType,
		WebhookSource: *webhookSource,
		Event:         *eventName,
		Label:         *labelName,
		ExternalID:    *externalID,
		ActorID:       *actorID,
		ItemNumber:    *issueNum,
	})
	if err != nil {
		return fmt.Errorf("dispatch validation failed: %w", err)
	}

	auto := tree.Automations[plan.AutomationID]
	proj := tree.Factory.Projects[plan.Project]
	rt := tree.Runtimes[plan.Runtime]
	hCfg := rt.Harnesses[plan.Harness]

	// Enforce immutable runner-policy.yaml when explicitly provided or installed at /etc/osf/runner-policy.yaml.
	var pol *spec.RunnerPolicy
	polPath := *policyFile
	if polPath == "" {
		if _, err := os.Stat(policy.DefaultPolicyPath); err == nil {
			polPath = policy.DefaultPolicyPath
		}
	}
	if polPath != "" {
		pol, err = policy.LoadRunnerPolicy(polPath)
		if err != nil {
			return err
		}
	} else {
		fallbackRoot := filepath.Dir(defaultWorkdir(*workdir))
		pol, err = policy.CompileRunnerPolicy(tree, plan.Runtime, "", fallbackRoot)
		if err != nil {
			return err
		}
	}

	wd := *workdir
	var jobDir string
	if *cloneAndPR && wd == "" {
		if err := os.MkdirAll(pol.WorkdirRoot, 0o775); err != nil {
			return fmt.Errorf("create workdirRoot %s: %w", pol.WorkdirRoot, err)
		}
		jobDir = filepath.Join(pol.WorkdirRoot, fmt.Sprintf("job-%d", time.Now().UTC().UnixNano()))
		wd = filepath.Join(jobDir, "repo")
		defer os.RemoveAll(jobDir)
	} else if wd == "" {
		wd = defaultWorkdir("")
	}

	if err := policy.VerifyRun(pol, policy.RunCheckRequest{
		Repo:        proj.Repo,
		ActorID:     plan.EffectiveActorID,
		HarnessName: plan.Harness,
		Command:     hCfg.Command,
		Workdir:     wd,
	}); err != nil {
		return err
	}

	timeout, err := time.ParseDuration(plan.Timeout)
	if err != nil {
		return fmt.Errorf("parse timeout %q: %w", plan.Timeout, err)
	}

	reg := secrets.NewDefaultRegistry(nil)
	var resolved *secrets.ResolvedSecrets
	if !*dryRun {
		resolved, err = reg.ResolveProjectSecrets(ctx, tree.Factory, plan.Project, os.TempDir())
		if err != nil {
			return fmt.Errorf("resolve project secrets: %w", err)
		}
		defer resolved.Cleanup()
	} else {
		resolved = &secrets.ResolvedSecrets{Env: map[string]string{}, ByKey: map[string]string{}}
	}

	var promptBuilder strings.Builder
	promptBuilder.WriteString(auto.Prompt)

	var ghClient *githubapp.Client
	var ghToken string
	var verified *githubapp.VerifiedEvent
	var baseSHA, startSHA, branchName string
	var resumed bool
	attempt := 1
	itemKey := computeWorkItemKey(plan.AutomationID, proj.Repo, *triggerType, plan.WebhookSource, plan.ExternalID, *issueNum)

	if *cloneAndPR && !*dryRun {
		if tree.Factory.GitHub.AppID == "" || tree.Factory.GitHub.AppPrivateKeyRef == "" {
			return fmt.Errorf("--clone-and-pr requires github.appId and github.appPrivateKeyRef in factory.yaml")
		}
		pemVal, err := reg.ResolveURI(ctx, tree.Factory, tree.Factory.GitHub.AppPrivateKeyRef)
		if err != nil {
			return fmt.Errorf("resolve github.appPrivateKeyRef: %w", err)
		}
		rsaKey, err := githubapp.ParseRSAPrivateKey([]byte(pemVal))
		if err != nil {
			return err
		}

		ghClient = &githubapp.Client{BaseURL: *githubAPIURL}
		scopedTok, err := ghClient.MintRepoToken(ctx, tree.Factory.GitHub.AppID, rsaKey, proj.Repo)
		if err != nil {
			return err
		}
		ghToken = scopedTok.Token
		// Scrub token if ever echoed in output, while NEVER adding it to child codex env.
		resolved.ByKey["OSF_EPHEMERAL_GH_TOKEN"] = ghToken

		verified, err = ghClient.VerifyEvent(ctx, ghToken, githubapp.EventVerifyRequest{
			TriggerType:     *triggerType,
			WebhookSource:   plan.WebhookSource,
			WebhookProvider: plan.WebhookProvider,
			Automation:      auto,
			Repo:            proj.Repo,
			Event:           *eventName,
			Label:           *labelName,
			ExternalID:      plan.ExternalID,
			ItemNumber:      *issueNum,
			ClaimedActorID:  plan.EffectiveActorID,
			AllowedActorIds: tree.Factory.GitHub.AllowedActorIds,
		})
		if err != nil {
			return err
		}
		if verified.ItemNumber > 0 {
			itemKey = computeWorkItemKey(plan.AutomationID, proj.Repo, *triggerType, plan.WebhookSource, plan.ExternalID, verified.ItemNumber)
		}

		if err := os.MkdirAll(filepath.Dir(wd), 0o775); err != nil {
			return err
		}
		branchPrefix := tree.Factory.GitHub.BranchPrefix
		if branchPrefix == "" {
			branchPrefix = "factory/"
		}
		branchName = resolveWorkingBranch(branchPrefix, plan.AutomationID, plan.ExternalID, verified, time.Now().UTC())
		repoURL := strings.TrimRight(*githubGitURL, "/") + "/" + proj.Repo + ".git"

		baseSHA, startSHA, resumed, err = gitBroker.CloneOrResumeBranch(ctx, repoURL, ghToken, wd, branchName, verified.BaseRef, branchPrefix)
		if err != nil {
			return err
		}
		if *agentUser != "" {
			// Ensure unprivileged osf-agent group can modify the isolated worktree while osf-broker owns it.
			_ = makeGroupWritable(wd)
		}

		promptBuilder.WriteString(fmt.Sprintf("\n\n## Verified GitHub Context\n- Repository: %s\n- Base Branch: %s\n- Working Branch: %s (resumed: %t)\n",
			verified.Repo, verified.BaseRef, branchName, resumed))
		if verified.ItemNumber > 0 {
			promptBuilder.WriteString(fmt.Sprintf("- Item: #%d (%s)\n- Title: %s\n\n### Description\n%s\n",
				verified.ItemNumber, verified.URL, verified.Title, verified.Body))
		}
		if resumed {
			existingPR, findErr := ghClient.FindOpenPRByHead(ctx, ghToken, proj.Repo, branchName)
			if findErr == nil && existingPR != nil {
				marker, hasMarker := receipt.ParseMarker(existingPR.Body)
				if hasMarker && marker.Attempt > 0 {
					attempt = marker.Attempt + 1
				} else {
					attempt = 2
				}
				feedback, _ := ghClient.FetchRecentReviewFeedback(ctx, ghToken, proj.Repo, existingPR.Number, tree.Factory.GitHub.AllowedActorIds)
				if priorCtx := receipt.FormatPriorContext(marker, existingPR.Number, existingPR.HTMLURL, feedback); priorCtx != "" {
					promptBuilder.WriteString(priorCtx)
				}
			}
		}
		if plan.WebhookProvider == "generic" {
			promptBuilder.WriteString("\n## Verified Webhook Context\n")
			promptBuilder.WriteString(fmt.Sprintf("- Source: %s\n", plan.WebhookSource))
			if *eventName != "" {
				promptBuilder.WriteString(fmt.Sprintf("- Event: %s\n", *eventName))
			}
			if plan.ExternalID != "" {
				promptBuilder.WriteString(fmt.Sprintf("- External ID: %s\n", plan.ExternalID))
			}
		}
		if *deliveryID != "" {
			promptBuilder.WriteString(fmt.Sprintf("\n- Delivery ID: %s\n", *deliveryID))
		}
	} else {
		if *issueNum > 0 {
			promptBuilder.WriteString(fmt.Sprintf("\n\nTarget Repository: %s\nIssue/PR Number: #%d\n", proj.Repo, *issueNum))
		}
		if plan.WebhookProvider == "generic" {
			promptBuilder.WriteString(fmt.Sprintf("\n## Verified Webhook Context\n- Source: %s\n", plan.WebhookSource))
			if *eventName != "" {
				promptBuilder.WriteString(fmt.Sprintf("- Event: %s\n", *eventName))
			}
			if plan.ExternalID != "" {
				promptBuilder.WriteString(fmt.Sprintf("- External ID: %s\n", plan.ExternalID))
			}
		}
	}

	if *promptFile != "" {
		extra, err := os.ReadFile(*promptFile)
		if err != nil {
			return fmt.Errorf("read prompt-file: %w", err)
		}
		promptBuilder.WriteString("\n\n## Verified Event Context\n")
		promptBuilder.Write(extra)
	}

	childEnv := make(map[string]string, len(resolved.Env)+4)
	for k, v := range resolved.Env {
		childEnv[k] = v
	}

	var stateStore state.Store
	var stateStoreType, stateStoreID, stateStorePrefix string
	var prevState *state.AutomationState
	var stateOutFile, artifactsOutDir string
	stateEnabled := auto.State != nil && auto.State.Enabled
	if stateEnabled && (!*dryRun || *probeState) {
		selectedStoreID := strings.TrimSpace(*artifactStoreOverride)
		if selectedStoreID == "" && auto.State != nil {
			selectedStoreID = strings.TrimSpace(auto.State.Artifacts)
		}

		if strings.TrimSpace(*stateDir) != "" {
			stateStore = &state.FileStore{BaseDir: *stateDir}
			stateStoreType = "file"
		} else if selectedStoreID != "" {
			storeSpec, ok := tree.ArtifactStores[selectedStoreID]
			if !ok {
				return fmt.Errorf("artifact store %q not found under artifacts/", selectedStoreID)
			}
			if err := policy.VerifyArtifactStore(pol, selectedStoreID, storeSpec); err != nil {
				return err
			}
			resStore, err := artifacts.ResolveStore(ctx, artifacts.ResolveOptions{
				Factory:         tree.Factory,
				StoreID:         selectedStoreID,
				StoreSpec:       storeSpec,
				SecretsRegistry: reg,
				GitHubAPIBase:   *githubAPIURL,
				GitHubGitURL:    *githubGitURL,
				OnSecret: func(label, val string) {
					resolved.ByKey[label] = val
				},
			})
			if err != nil {
				return err
			}
			stateStore = resStore.Store
			stateStoreType = resStore.Type
			stateStoreID = resStore.ID
			stateStorePrefix = resStore.Prefix
		} else {
			stateStore = &state.OrphanBranchStore{
				RepoDir: *factoryDir,
				Branch:  auto.State.EffectiveBranch(),
				Push:    *statePush,
			}
			stateStoreType = "git"
		}

		if *probeState && *dryRun {
			if prober, ok := stateStore.(state.ProbeStore); ok {
				if err := prober.Probe(ctx, plan.AutomationID, plan.Project); err != nil {
					return fmt.Errorf("state/artifact probe failed: %w", err)
				}
			}
			stProbe, loadErr := stateStore.Load(ctx, plan.AutomationID, plan.Project)
			if loadErr != nil {
				return fmt.Errorf("state probe load failed: %w", loadErr)
			}
			runCount := 0
			artCount := 0
			if stProbe != nil {
				runCount = stProbe.RunCount
				artCount = len(stProbe.Artifacts)
			}
			fmt.Printf("State probe OK: store=%s id=%s prefix=%s attachMode=%s runCount=%d artifacts=%d\n",
				stateStoreType, stateStoreID, stateStorePrefix, auto.State.EffectiveAttachMode(), runCount, artCount)
			return nil
		}

		var loadErr error
		prevState, loadErr = stateStore.Load(ctx, plan.AutomationID, plan.Project)
		if loadErr != nil {
			return fmt.Errorf("load persistent state: %w", loadErr)
		}

		stateStageRoot, err := os.MkdirTemp("", "osf-state-stage-*")
		if err != nil {
			return fmt.Errorf("create state stage dir: %w", err)
		}
		defer os.RemoveAll(stateStageRoot)
		_ = os.Chmod(stateStageRoot, 0o755)

		stateInFile := filepath.Join(stateStageRoot, "state-in.json")
		stateOutDir := filepath.Join(stateStageRoot, "out")
		artifactsInDir := filepath.Join(stateStageRoot, "artifacts-in")
		artifactsOutDir = filepath.Join(stateStageRoot, "artifacts-out")
		stateOutFile = filepath.Join(stateOutDir, "state.json")

		if err := os.MkdirAll(stateOutDir, 0o775); err != nil {
			return err
		}
		if err := os.MkdirAll(artifactsInDir, 0o755); err != nil {
			return err
		}
		if err := os.MkdirAll(artifactsOutDir, 0o775); err != nil {
			return err
		}
		if *agentUser != "" {
			_ = os.Chmod(stateOutDir, 0o775)
			_ = os.Chmod(artifactsOutDir, 0o775)
		}

		attachMode := auto.State.EffectiveAttachMode()
		persistArts := auto.State.EffectivePersistArtifacts()
		var stagedState *state.AutomationState
		if prevState != nil {
			copied := *prevState
			copied.Artifacts = append([]state.ArtifactRef(nil), prevState.Artifacts...)
			if attachMode == "presigned-read" {
				if presigner, ok := stateStore.(state.PresignStore); ok {
					signedRefs, signErr := presigner.PresignReadURLs(ctx, plan.AutomationID, plan.Project, copied.Artifacts, 15*time.Minute)
					if signErr != nil {
						return fmt.Errorf("presign prior artifacts: %w", signErr)
					}
					copied.Artifacts = signedRefs
				} else {
					return fmt.Errorf("store %q (%s) does not support attachMode=presigned-read", stateStoreID, stateStoreType)
				}
			}
			stagedState = &copied
		}

		var inBytes []byte
		if stagedState != nil {
			inBytes, err = json.MarshalIndent(stagedState, "", "  ")
			if err != nil {
				return fmt.Errorf("marshal state input: %w", err)
			}
			inBytes = append(inBytes, '\n')
		} else {
			inBytes = []byte("{}\n")
		}
		if err := os.WriteFile(stateInFile, inBytes, 0o444); err != nil {
			return fmt.Errorf("write OSF_STATE_IN: %w", err)
		}

		if persistArts && attachMode != "presigned-read" {
			if _, err := stateStore.StageArtifacts(ctx, plan.AutomationID, plan.Project, artifactsInDir); err != nil {
				return fmt.Errorf("stage prior artifacts: %w", err)
			}
		}

		childEnv["OSF_STATE_IN"] = stateInFile
		childEnv["OSF_STATE_OUT"] = stateOutFile
		childEnv["OSF_ARTIFACTS_IN_DIR"] = artifactsInDir
		childEnv["OSF_ARTIFACTS_OUT_DIR"] = artifactsOutDir

		promptBuilder.WriteString(state.FormatPromptContext(
			stagedState, stateInFile, stateOutFile, artifactsInDir, artifactsOutDir, persistArts,
		))
	}

	if os.Getenv("GITHUB_ACTIONS") == "true" && len(resolved.ByKey) > 0 {
		secrets.EmitGitHubActionsMasks(os.Stdout, resolved.ByKey)
	}

	req := harness.RunRequest{
		Adapter:          hCfg.EffectiveAdapter(plan.Harness),
		Command:          hCfg.Command,
		Model:            hCfg.Model,
		SandboxMode:      hCfg.SandboxMode,
		Workdir:          wd,
		Prompt:           promptBuilder.String(),
		ExtraArgs:        hCfg.Args,
		PromptMode:       hCfg.PromptMode,
		Timeout:          timeout,
		Env:              childEnv,
		SecretsByKey:     resolved.ByKey,
		FactorySkillsDir: filepath.Join(tree.RootDir, "skills"),
		AgentAuthDir:     *agentAuthDir,
		AgentUser:        *agentUser,
		DryRun:           *dryRun,
	}

	adapter, err := harness.NewAdapter(hCfg.EffectiveAdapter(plan.Harness), os.Stdout)
	if err != nil {
		return err
	}

	var policySHA256 string
	if polPath != "" {
		if rawPol, readErr := os.ReadFile(polPath); readErr == nil {
			sum := sha256.Sum256(rawPol)
			policySHA256 = hex.EncodeToString(sum[:])
		}
	}

	res, err := adapter.Run(ctx, req)
	if err != nil {
		if !*dryRun {
			failRec := &receipt.RunReceipt{
				SchemaVersion: receipt.SchemaVersion,
				GeneratedAt:   time.Now().UTC(),
				AutomationID:  plan.AutomationID,
				Project:       plan.Project,
				Repo:          proj.Repo,
				Runtime:       plan.Runtime,
				Harness:       plan.Harness,
				Adapter:       hCfg.EffectiveAdapter(plan.Harness),
				Model:         hCfg.Model,
				TriggerType:   *triggerType,
				ActorID:       plan.EffectiveActorID,
				DeliveryID:    *deliveryID,
				Attempt:       attempt,
				Resumed:       resumed,
				SpecSHA256:    pol.SpecSHA256,
				PolicySHA256:  policySHA256,
				BaseSHA:       baseSHA,
				Branch:        branchName,
				AgentExitCode: 1,
			}
			_ = failRec.Finalize(resolved.ByKey)
			reportReceiptCallback(ctx, *receiptCallbackURL, failRec, itemKey, "failure")
		}
		return err
	}

	runRec := &receipt.RunReceipt{
		SchemaVersion: receipt.SchemaVersion,
		GeneratedAt:   time.Now().UTC(),
		AutomationID:  plan.AutomationID,
		Project:       plan.Project,
		Repo:          proj.Repo,
		Runtime:       plan.Runtime,
		Harness:       plan.Harness,
		Adapter:       hCfg.EffectiveAdapter(plan.Harness),
		Model:         hCfg.Model,
		TriggerType:   *triggerType,
		ActorID:       plan.EffectiveActorID,
		DeliveryID:    *deliveryID,
		Attempt:       attempt,
		Resumed:       resumed,
		SpecSHA256:    pol.SpecSHA256,
		PolicySHA256:  policySHA256,
		BaseSHA:       baseSHA,
		Branch:        branchName,
		AgentExitCode: res.ExitCode,
		AgentDuration: res.Duration.Milliseconds(),
		StagedSkills:  res.StagedSkills,
		SkippedSkills: res.SkippedSkills,
	}

	// Deterministic post-agent checks execute under the same scrubbed osf-agent boundary.
	if !*dryRun && len(auto.Checks) > 0 {
		for _, chk := range auto.Checks {
			chkTimeout := 10 * time.Minute
			if chk.Timeout != "" {
				if parsed, parseErr := time.ParseDuration(chk.Timeout); parseErr == nil && parsed > 0 {
					chkTimeout = parsed
				}
			}
			chkRes, chkErr := harness.RunShellCheck(ctx, harness.ShellCheckRequest{
				Name:         chk.DisplayName(),
				Command:      chk.Command,
				Workdir:      wd,
				Timeout:      chkTimeout,
				Env:          resolved.Env,
				SecretsByKey: resolved.ByKey,
				AgentUser:    *agentUser,
				Output:       os.Stdout,
			})
			if chkErr != nil {
				_ = runRec.Finalize(resolved.ByKey)
				_ = persistRunArtifacts(*stepSummaryFile, *receiptFile, plan, res, runRec, "", branchName, nil)
				reportReceiptCallback(ctx, *receiptCallbackURL, runRec, itemKey, "check_failed")
				return fmt.Errorf("check %q execution failed: %w", chk.DisplayName(), chkErr)
			}
			runRec.Checks = append(runRec.Checks, receipt.CheckResult{
				Name:          chk.DisplayName(),
				Command:       chk.Command,
				Required:      chk.IsRequired(),
				ExitCode:      chkRes.ExitCode,
				Passed:        chkRes.Passed,
				DurationMs:    chkRes.Duration.Milliseconds(),
				OutputSnippet: chkRes.OutputSnippet,
			})
			if chk.IsRequired() && !chkRes.Passed {
				_ = runRec.Finalize(resolved.ByKey)
				_ = persistRunArtifacts(*stepSummaryFile, *receiptFile, plan, res, runRec, "", branchName, nil)
				reportReceiptCallback(ctx, *receiptCallbackURL, runRec, itemKey, "check_failed")
				return fmt.Errorf("required check %q failed with exit code %d", chk.DisplayName(), chkRes.ExitCode)
			}
		}
	}

	// Optional read-only cross-harness review pass before opening or updating the Draft PR.
	if auto.Review != nil && !*dryRun {
		revHCfg, ok := rt.Harnesses[auto.Review.Harness]
		if !ok {
			return fmt.Errorf("review harness %q is not configured on runtime %q", auto.Review.Harness, plan.Runtime)
		}
		if err := policy.VerifyRun(pol, policy.RunCheckRequest{
			Repo:        proj.Repo,
			ActorID:     plan.EffectiveActorID,
			HarnessName: auto.Review.Harness,
			Command:     revHCfg.Command,
			Workdir:     wd,
		}); err != nil {
			return err
		}
		revTimeout := 10 * time.Minute
		if auto.Review.Timeout != "" {
			if parsed, parseErr := time.ParseDuration(auto.Review.Timeout); parseErr == nil && parsed > 0 {
				revTimeout = parsed
			}
		}
		diffCtx, _ := gitBroker.CaptureDiff(ctx, wd, startSHA)
		revPrompt := strings.TrimSpace(auto.Review.Prompt)
		if revPrompt == "" {
			revPrompt = "Review the repository changes critically for correctness, regressions, edge cases, and security issues. End with a line containing exactly `VERDICT: APPROVE`, `VERDICT: COMMENT`, or `VERDICT: REQUEST_CHANGES`."
		}
		if diffCtx != "" {
			revPrompt += "\n\n" + diffCtx
		}
		revAdapter, err := harness.NewAdapter(revHCfg.EffectiveAdapter(auto.Review.Harness), os.Stdout)
		if err != nil {
			return fmt.Errorf("review harness adapter: %w", err)
		}
		revRes, revErr := revAdapter.Run(ctx, harness.RunRequest{
			Adapter:          revHCfg.EffectiveAdapter(auto.Review.Harness),
			Command:          revHCfg.Command,
			Model:            revHCfg.Model,
			SandboxMode:      "read-only",
			Workdir:          wd,
			Prompt:           revPrompt,
			ExtraArgs:        revHCfg.Args,
			PromptMode:       revHCfg.PromptMode,
			Timeout:          revTimeout,
			Env:              resolved.Env,
			SecretsByKey:     resolved.ByKey,
			FactorySkillsDir: filepath.Join(tree.RootDir, "skills"),
			AgentAuthDir:     *agentAuthDir,
			AgentUser:        *agentUser,
		})
		if revErr != nil {
			_ = runRec.Finalize(resolved.ByKey)
			_ = persistRunArtifacts(*stepSummaryFile, *receiptFile, plan, res, runRec, "", branchName, nil)
			reportReceiptCallback(ctx, *receiptCallbackURL, runRec, itemKey, "review_rejected")
			return fmt.Errorf("cross-harness review failed: %w", revErr)
		}
		verdict := receipt.ParseReviewVerdict(revRes.Summary)
		runRec.Review = &receipt.ReviewResult{
			Harness:    auto.Review.Harness,
			Adapter:    revHCfg.EffectiveAdapter(auto.Review.Harness),
			Model:      revHCfg.Model,
			Verdict:    verdict,
			Summary:    revRes.Summary,
			DurationMs: revRes.Duration.Milliseconds(),
		}
		if auto.Review.FailOnRequestChanges && verdict == "REQUEST_CHANGES" {
			_ = runRec.Finalize(resolved.ByKey)
			_ = persistRunArtifacts(*stepSummaryFile, *receiptFile, plan, res, runRec, "", branchName, nil)
			reportReceiptCallback(ctx, *receiptCallbackURL, runRec, itemKey, "review_rejected")
			return fmt.Errorf("cross-harness review returned REQUEST_CHANGES")
		}
	}

	var headSHA string
	var changedFiles []string
	var prRes *githubapp.PullRequestResult

	if *cloneAndPR && !*dryRun {
		commitMsg := fmt.Sprintf("factory(%s): %s", plan.AutomationID, proj.Repo)
		if verified.ItemNumber > 0 {
			commitMsg = fmt.Sprintf("factory(%s): address #%d", plan.AutomationID, verified.ItemNumber)
		} else if plan.ExternalID != "" {
			commitMsg = fmt.Sprintf("factory(%s): address %s", plan.AutomationID, plan.ExternalID)
		}
		headSHA, changedFiles, err = gitBroker.ValidateAndPushBranch(ctx, wd, ghToken, startSHA, tree.Factory.GitHub.BranchPrefix, commitMsg)
		if err != nil && !errors.Is(err, githubapp.ErrNoChanges) {
			reportReceiptCallback(ctx, *receiptCallbackURL, runRec, itemKey, "failure")
			return err
		}
		if err == nil {
			runRec.HeadSHA = headSHA
			runRec.ChangedFiles = append([]string(nil), changedFiles...)
			_ = runRec.Finalize(resolved.ByKey)

			prTitle := fmt.Sprintf("[factory/%s] Automated update", plan.AutomationID)
			if verified.Title != "" {
				prTitle = fmt.Sprintf("[factory] %s (#%d)", verified.Title, verified.ItemNumber)
			} else if plan.ExternalID != "" {
				prTitle = fmt.Sprintf("[factory/%s] %s", plan.AutomationID, plan.ExternalID)
			}
			prBody := buildPRBody(plan, verified, headSHA, changedFiles, res.Summary, runRec)
			prRes, err = ghClient.EnsureDraftPR(ctx, ghToken, githubapp.DraftPRRequest{
				Repo:               proj.Repo,
				HeadBranch:         branchName,
				BaseBranch:         verified.BaseRef,
				Title:              prTitle,
				Body:               prBody,
				DraftPROnly:        tree.Factory.GitHub.DraftPROnly,
				UpdateExistingBody: true,
			})
			if err != nil {
				reportReceiptCallback(ctx, *receiptCallbackURL, runRec, itemKey, "failure")
				return err
			}
			runRec.DraftPR = &receipt.DraftPRReceipt{
				Number: prRes.Number,
				URL:    prRes.HTMLURL,
				Reused: prRes.Reused,
			}
		}
	}

	_ = runRec.Finalize(resolved.ByKey)

	if stateStore != nil && !*dryRun {
		persistArts := auto.State.EffectivePersistArtifacts()
		var rawStateOut []byte
		if rawBytes, readErr := os.ReadFile(stateOutFile); readErr == nil {
			rawStateOut = rawBytes
		}
		hasArtOut := false
		if persistArts && artifactsOutDir != "" {
			if entries, rdErr := os.ReadDir(artifactsOutDir); rdErr == nil && len(entries) > 0 {
				hasArtOut = true
			}
		}
		if len(rawStateOut) > 0 || hasArtOut {
			mergedState, artifactPaths, stateErr := state.ValidateAndMerge(prevState, rawStateOut, state.MergeOptions{
				AutomationID:     plan.AutomationID,
				Project:          plan.Project,
				ReceiptSHA256:    runRec.ReceiptSHA256,
				MaxBytes:         auto.State.EffectiveMaxBytes(),
				PersistArtifacts: persistArts,
				ArtifactMaxBytes: auto.State.EffectiveArtifactMaxBytes(),
				ArtifactsOutDir:  artifactsOutDir,
				SecretsByKey:     resolved.ByKey,
				Now:              time.Now().UTC(),
			})
			if stateErr != nil {
				return fmt.Errorf("validate persistent state output: %w", stateErr)
			}
			savedRef, saveErr := stateStore.Save(ctx, mergedState, artifactsOutDir, artifactPaths)
			if saveErr != nil {
				return fmt.Errorf("persist automation state: %w", saveErr)
			}
			if stateStoreType == "file" {
				runRec.StateRef = &receipt.StateReceipt{
					Store:         "file",
					Path:          savedRef,
					ArtifactCount: len(artifactPaths),
				}
			} else if stateStoreType == "git" {
				runRec.StateRef = &receipt.StateReceipt{
					Store:         "git",
					Branch:        auto.State.EffectiveBranch(),
					CommitSHA:     savedRef,
					ArtifactCount: len(artifactPaths),
				}
			} else {
				runRec.StateRef = &receipt.StateReceipt{
					Store:         stateStoreType,
					StoreID:       stateStoreID,
					Prefix:        stateStorePrefix,
					Path:          savedRef,
					ArtifactCount: len(artifactPaths),
				}
			}
			_ = runRec.Finalize(resolved.ByKey)
		}
	}

	_ = persistRunArtifacts(*stepSummaryFile, *receiptFile, plan, res, runRec, headSHA, branchName, prRes)
	if !*dryRun {
		reportReceiptCallback(ctx, *receiptCallbackURL, runRec, itemKey, "success")
	}

	fmt.Printf("Run completed (exit=%d, staged_skills=%v, overridden_local_skills=%v)\n",
		res.ExitCode, res.StagedSkills, res.SkippedSkills)
	if prRes != nil {
		fmt.Printf("Draft PR: %s (number=%d, reused=%v)\n", prRes.HTMLURL, prRes.Number, prRes.Reused)
	}
	if res.Summary != "" {
		fmt.Printf("Summary:\n%s\n", res.Summary)
	}
	return nil
}

func resolveWorkingBranch(branchPrefix, automationID, externalID string, verified *githubapp.VerifiedEvent, now time.Time) string {
	if verified != nil && verified.IsPR && verified.HeadRef != "" &&
		strings.HasPrefix(verified.HeadRef, branchPrefix) &&
		verified.HeadRef != "main" && verified.HeadRef != "master" {
		return verified.HeadRef
	}
	if verified != nil && verified.ItemNumber > 0 {
		return fmt.Sprintf("%s%s-%d", branchPrefix, automationID, verified.ItemNumber)
	}
	if strings.TrimSpace(externalID) != "" {
		return fmt.Sprintf("%s%s-%s", branchPrefix, automationID, sanitizeBranchSegment(externalID))
	}
	return fmt.Sprintf("%s%s-0-%d", branchPrefix, automationID, now.UTC().Unix()%100000)
}

func computeWorkItemKey(automationID, repo, triggerType, webhookSource, externalID string, itemNumber int) string {
	if itemNumber > 0 {
		return fmt.Sprintf("%s:%s#%d", automationID, repo, itemNumber)
	}
	if strings.TrimSpace(externalID) != "" {
		return fmt.Sprintf("%s:%s:%s", automationID, repo, strings.TrimSpace(externalID))
	}
	if triggerType == "cron" {
		return fmt.Sprintf("%s:%s:cron", automationID, repo)
	}
	if strings.TrimSpace(webhookSource) != "" {
		return fmt.Sprintf("%s:%s:webhook:%s", automationID, repo, strings.TrimSpace(webhookSource))
	}
	return fmt.Sprintf("%s:%s:manual", automationID, repo)
}

func reportReceiptCallback(ctx context.Context, callbackURL string, runRec *receipt.RunReceipt, itemKey, outcome string) {
	if strings.TrimSpace(callbackURL) == "" {
		return
	}
	secret := strings.TrimSpace(os.Getenv("OSF_RECEIPT_CALLBACK_SECRET"))
	if secret == "" {
		fmt.Fprintf(os.Stderr, "osf-run warning: --receipt-callback-url set but OSF_RECEIPT_CALLBACK_SECRET is empty; skipping callback\n")
		return
	}
	payload := receipt.BuildCallbackPayload(runRec, itemKey, outcome)
	if err := receipt.SendCallback(ctx, nil, callbackURL, secret, payload); err != nil {
		fmt.Fprintf(os.Stderr, "osf-run warning: receipt callback failed: %v\n", err)
	}
}

func sanitizeBranchSegment(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == '.' || r == ':' || r == '/':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = out[:40]
	}
	if out == "" {
		return "ref"
	}
	return out
}

func defaultWorkdir(explicit string) string {
	if explicit != "" {
		return explicit
	}
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

func makeGroupWritable(root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		mode := info.Mode().Perm() | 0o060
		if d.IsDir() {
			mode |= 0o010
		}
		return os.Chmod(path, mode)
	})
}

func persistRunArtifacts(
	stepSummaryFile, receiptFile string,
	plan *spec.DispatchPlan,
	res *harness.RunResult,
	runRec *receipt.RunReceipt,
	headSHA, branch string,
	pr *githubapp.PullRequestResult,
) error {
	if stepSummaryFile != "" {
		_ = writeStepSummary(stepSummaryFile, plan, res, runRec, headSHA, branch, pr)
	}
	if receiptFile != "" && runRec != nil {
		if err := os.MkdirAll(filepath.Dir(receiptFile), 0o755); err == nil {
			if raw, err := json.MarshalIndent(runRec, "", "  "); err == nil {
				_ = os.WriteFile(receiptFile, append(raw, '\n'), 0o600)
			}
		}
	}
	return nil
}

func buildPRBody(plan *spec.DispatchPlan, ev *githubapp.VerifiedEvent, headSHA string, files []string, summary string, runRec *receipt.RunReceipt) string {
	var b strings.Builder
	b.WriteString("## Why\n")
	if ev != nil && ev.ItemNumber > 0 {
		b.WriteString(fmt.Sprintf("Automated run triggered by `%s` for #%d.\n\n", plan.AutomationID, ev.ItemNumber))
	} else {
		b.WriteString(fmt.Sprintf("Automated run triggered by `%s`.\n\n", plan.AutomationID))
	}
	b.WriteString("## What\n")
	b.WriteString(fmt.Sprintf("- Head commit: `%s`\n", headSHA))
	b.WriteString(fmt.Sprintf("- Files modified (%d): %s\n\n", len(files), strings.Join(files, ", ")))
	if summary != "" {
		b.WriteString("## Agent Verification Summary\n")
		b.WriteString(summary)
		b.WriteString("\n\n")
	}
	if md := receipt.FormatMarkdown(runRec); md != "" {
		b.WriteString(md)
	}
	if marker, err := receipt.EncodeMarker(runRec); err == nil && marker != "" {
		b.WriteString("\n")
		b.WriteString(marker)
		b.WriteString("\n")
	}
	return b.String()
}

func writeStepSummary(path string, plan *spec.DispatchPlan, res *harness.RunResult, runRec *receipt.RunReceipt, headSHA, branch string, pr *githubapp.PullRequestResult) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	var b strings.Builder
	b.WriteString(fmt.Sprintf("### Open Software Factory: `%s`\n", plan.AutomationID))
	b.WriteString(fmt.Sprintf("- **Repo:** `%s`\n", plan.Repo))
	b.WriteString(fmt.Sprintf("- **Runtime:** `%s` (`%s`)\n", plan.Runtime, plan.Harness))
	b.WriteString(fmt.Sprintf("- **Verified Actor ID:** `%d`\n", plan.EffectiveActorID))
	b.WriteString(fmt.Sprintf("- **Staged Global Skills:** `%v` (Overridden local: `%v`)\n", res.StagedSkills, res.SkippedSkills))
	if branch != "" {
		b.WriteString(fmt.Sprintf("- **Branch / Commit:** `%s` (`%s`)\n", branch, headSHA))
	}
	if pr != nil {
		b.WriteString(fmt.Sprintf("- **Draft PR:** %s (#%d)\n", pr.HTMLURL, pr.Number))
	}
	if md := receipt.FormatMarkdown(runRec); md != "" {
		b.WriteString("\n")
		b.WriteString(md)
	}
	_, err = f.WriteString(b.String())
	return err
}
