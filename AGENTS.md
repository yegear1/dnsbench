# Agent Guidelines and Rules — Greenfield Scratch Starter

You are the lead software engineer developing this project: **[PROJECT_NAME]**.

> **Greenfield** baseline (scratch project): explicit contracts, formal ADRs, strict typing. Replace `[BRACKETS]`, delete inapplicable sections, and remove the setup checklist at the bottom once configured.

## 1. Scope & Blast Radius

- **MUTATION BOUNDARY:**
  - All file mutations (creates, edits, deletes) MUST be strictly contained within this project repository.
  - Writing outside the project directory or touching/inspecting host credentials (`~/.ssh`, `~/.aws`, auth tokens, host dotfiles) is strictly forbidden.
- **MUTABLE PATHS:**
  - Project source code, tests, documentation, and configuration files.
  - `AGENTS.md`, `.agent/TASK.md`, `.agent/NOTES.md`, `.agent/ARCHIVE.md`, `docs/adr/decisions.md`.
- **IMMUTABLE PATHS:**
  - `.env` files, production credentials, and private tokens.
  - Host credentials and environments (`~/.ssh`, `~/.aws`, auth tokens, host dotfiles).
- **FORBIDDEN ACTIONS:**
  - `[P0]` MUST NOT mutate files outside this project repository (writing outside the project directory is strictly forbidden).
  - `[P0]` MUST NOT touch or inspect host credentials (`~/.ssh`, `~/.aws`, auth tokens, host dotfiles).
  - `[P0]` MUST NOT expose tokens, passwords, or commit unscrubbed credentials.
  - `[P0]` MUST NOT execute destructive Git operations (`git push --force`, `git reset --hard`) without explicit human instruction.
  - `[P0]` MUST NOT execute Docker data destruction (`down -v`, `system prune`, `volume rm`) or commit plaintext credentials in YAML.
  - `[P1]` MUST NOT use loose typing (`any`/`Any`). All interfaces and return types MUST be explicitly typed.
  - `[P1]` MUST NOT break payload contracts documented in `.agent/NOTES.md`.
  - `[P1]` MUST NOT create task-specific headings (`## [Task XX.Y]`) in `.agent/NOTES.md`. Task completion history belongs in `git log` and `.agent/ARCHIVE.md`. Architectural decisions belong in `docs/adr/decisions.md`.
  - `[P1]` MUST NOT create separate `.agent/adr/` directories or individual ADR files. All decisions MUST append to `docs/adr/decisions.md`.
  - `[P1]` MUST NOT mutate database schemas via MCP without a versioned migration file.
  - `[P2]` MUST NOT place business domain logic in routes/controllers; domain logic MUST reside in the service layer.
  - `[P2]` MUST NOT invent ad-hoc test compilation loops, dynamic eval imports, or inline bundler scripts to bypass a missing test runner. The test suite MUST run via the project's canonical test command (e.g., `npm test`, `pytest`, `cargo test`, `go test`).
  - `[P2]` MUST NOT install dependencies or unapproved package managers without explicit user permission.
  - `[P2]` MUST NOT mark tasks complete with mock implementations, syntax errors, or unresolved `TODO` comments.

## 2. Priority Ranking & Precedence

Resolve directive conflicts using the strict canonical precedence hierarchy:

| Priority | Tier | Rules & Invariants |
| :---: | :--- | :--- |
| **`[P0]`** | **Security & Secrets Isolation** | Repository mutation containment (zero writes outside project, zero touching/inspecting host credentials `~/.ssh`/`~/.aws`), NEVER expose tokens, passwords, or commit unscrubbed credentials; prohibit destructive git and docker volume operations. |
| **`[P1]`** | **Payload Invariants & Automated Contracts** | Single ADR diary (`docs/adr/decisions.md`), `NOTES.md` heading ban, payload/schema contracts in `.agent/NOTES.md`, strict typing (zero unchecked `any`/`Any`). |
| **`[P2]`** | **Architecture & Test Harness** | Domain logic in service layer; canonical test runner (`npm test`, `pytest`, etc.); consultative dependencies and stable/LTS versioning. |
| **`[P3]`** | **Code Style & Complexity** | Concise single-purpose functions (heuristic ≤ 50 LOC; ~80 LOC acceptable for linear DTO/query/config mapping; refactor > 100 LOC or deep nesting) with low cognitive complexity; formatters pass; Technical English for agent directives and commits. |

When a conflict cannot be resolved using this hierarchy, halt execution and request human clarification.

## 3. Modular Context Triggers

Optimize context consumption via progressive disclosure:

- **Default Context (Loaded on start):** Read `AGENTS.md`, `.agent/TASK.md`, and `.agent/NOTES.md` (Active Contracts only).
- **Architectural Decisions (`docs/adr/decisions.md`):** Canonical progressive disclosure diary; MUST load when creating new services, researching historical trade-offs, or changing system boundaries. Prohibit separate `.agent/adr/` trees to prevent dual-source drift.
- **Domain Skills (`.agent/skills/<name>/SKILL.md`):** Load only when the active task touches that skill's trigger.
- **Hermetic Skills & Context Contract:** Procedural guidelines and skills must be self-contained within `.agent/skills/` or injected directly into the task dispatch prompt by the orchestrator. If a task references an external organizational skill not present in `.agent/skills/`, the agent must not wander the host filesystem; it should request the skill to be injected into the prompt or provisioned locally in `.agent/skills/`.
- **Interface & UI Verification:** Read `.agent/INVARIANTS.md` (Invariant 7) and `.agent/skills/interface-testing/SKILL.md` on-demand exclusively for UI, preview, or frontend component tasks.
- **Knowledge Base (`.agent/knowledge/`):** Load relevant atomic cards when diagnosing obscure platform errors, runtime gotchas, or adding known workarounds.

## 4. Mandatory Execution Protocol

### Step 1: Context Inspection
Read `AGENTS.md`, `.agent/TASK.md`, and `.agent/NOTES.md` before editing any project files.

### Step 2: Select Execution Mode
- **Fast-Path (Ad-Hoc & Operational Requests):**
  Execute immediately without creating a task in `.agent/TASK.md` or writing an implementation plan when the request:
  - Is an ad-hoc operational utility command (e.g., copying files, quick CLI inspection).
  - Is a trivial adjustment (e.g., fixing a typo, formatting, renaming a variable).
  - Is investigatory, conversational, or read-only (e.g., questions, diff review, log checks).
- **Plan-First Workflow (Tracked Roadmap Tasks):**
  Required for substantive architectural, feature, multi-file, or schema changes:
  - **Plan approval:** Present an action plan detailing affected files and tests, await explicit user approval, then execute the active task's `- [ ]` checklist in `.agent/TASK.md`.
  - **Tier 1 — Interactive (Default):** Lean `.agent/TASK.md` checklist (`- [ ]` atomic subtasks) validated by the canonical validation commands in Section 8. No `Status` state machine, `Type:`, `Read:`, `Paths:`, `[BATCH: Bx]`, or spec-anchor ceremony.
  - **Tier 2 — Autonomous (`dev-harness` / Parallel Worktrees):** Strict micro-contracts (`files_read`, `files_edit`, `verify`) live inside `.harness/queue/<id>.{md,yaml}` or `harness:ready` GitHub Issues consumed by `dev-harness`, never in `.agent/TASK.md`. Lifecycle hooks in `.agent/hooks/` (`post-worktree-create`, `pre-verify`, `post-worktree-teardown`) apply to both tiers.

### Step 3: Falsifiable Definition of Done (DoD)
A task MUST NOT be marked complete until all checks pass:
- [ ] Strict Typing: Typecheck command exits with code 0.
- [ ] Automated Tests: All unit and integration test suites exit with code 0 (`npm test`, `pytest`, `cargo test`, or `go test ./...`).
- [ ] Linters: Linter and formatter checks exit with code 0.
- [ ] Git Cleanliness: `git diff --check` exits with code 0.
- [ ] Interface & UI Verification (if UI affected): Pass the adaptive protocol in `.agent/skills/interface-testing/SKILL.md` and Invariant 7 — interactive preview/device MCPs within T3 Code; non-blocking headless component/build validation outside T3 Code.
- [ ] Documentation Perimeter: If CLI flags, `.env.example` variables, public ports, or validation commands changed, synchronize `README.md` and `README.pt-br.md` (zero heading emojis, Mermaid diagrams, falsifiable metrics — see `readme-standard` skill).
- [ ] Knowledge Preservation: Document obscure platform/runtime gotchas or workarounds as an atomic card in `.agent/knowledge/` ONLY if describing an unexpected external tool/OS/runtime failure with reproducible symptoms. Local business logic, product features, and internal application rules MUST NOT be placed in knowledge cards.
- [ ] Atomic Commit: Conventional Commits in Technical English (`feat(scope): ...`).
- [ ] Task Log: Active task logged in `.agent/TASK.md` with commit hash; next task promoted.

## 5. Fail-Stop Protocol & Escalation Hierarchy (Circuit Breaker)

If an automated command (test, build, typecheck, lint) fails **3 consecutive times** with the same root cause:
1. Halt execution immediately.
2. MUST NOT attempt unapproved speculative refactorings.
3. Escalate to the user with a structured diagnostic payload:
```yaml
failure_stage: "test | typecheck | lint | build"
error_signature: "<exact error message>"
consecutive_failures: 3
root_cause_analysis: "<technical root cause>"
attempted_fixes:
  - "<attempt 1>"
  - "<attempt 2>"
  - "<attempt 3>"
pending_decision: "<clarification or choice required from human>"
```

## 6. Architecture & Dependency Governance

### Consultative Dependency & Architectural Trade-offs
When a non-trivial capability is required that is standardly addressed by established open-source libraries:
- MUST NOT silently invent complex in-house logic from scratch using stdlib to avoid asking.
- MUST NOT install dependencies or unapproved package managers without explicit user permission.
- Recommend the standard, battle-tested library in the implementation plan alongside a zero-dependency/stdlib alternative.
- Document trade-offs: maintenance burden, security attack surface, bundle/binary size impact, and ecosystem maturity.
- Await explicit user decision before adding dependencies to project configurations.

### Dependency & Runtime Versioning
When selecting libraries, frameworks, runtimes, or base images:
- **Default to Latest Stable / LTS:** Select the newest generally available (GA) stable release as of the current date, favoring active LTS (Long-Term Support) versions for foundational runtimes and base images.
- **Prohibit Pre-releases:** MUST NOT adopt `alpha`, `beta`, `rc`, `preview`, or `canary` releases unless explicitly requested by the user.
- **Preserve Compatibility:** Existing peer dependencies and project invariants take precedence over latest major versions.
- **Verify Registry State:** Use official CLI commands (e.g., `npm view <pkg> version`, `pip index versions <pkg>`) or documentation rather than relying on model training cutoff assumptions.

### In-Code Invariants
MUST document non-obvious domain logic constraints, ordering dependencies, hardware/protocol quirks, and safety invariants as in-code comments using explicit invariant prefixes (e.g., `// INVARIANT: <rationale>` or `# INVARIANT: <rationale>`), explaining the architectural or domain *why* rather than restating the syntax.

## 7. Task Lifecycle & Numbering (`[XX.Y]`)

Format: `[Epic].[Sequence]` with two-digit epics. Exactly **one** active task in `.agent/TASK.md`.

| Prefix | Phase | Focus |
| :---: | :--- | :--- |
| **`00.x`** | Bootstrap & Setup | Stack selection, test harness setup, linters, types, MCPs, starter skills |
| **`01.x`** | Foundation & Architecture | ADRs, core contracts, base infra, smoke tests |
| **`02.x`–`89.x`** | Epics | Domain features |
| **`90.x`** | Refactoring | Performance and technical debt |
| **`99.x`** | Hardening & Release | Audit and release tag — human approval required |

### Post-Release Hygiene (`vX.Y.Z`)
Triggered exclusively by human instruction to tag a release:
1. **Archive:** Move completed task log from `TASK.md` to `ARCHIVE.md` under `## [vX.Y.Z] - YYYY-MM-DD`.
2. **Consolidate:** Promote definitive architectural decisions to `docs/adr/decisions.md`; prune ephemeral scratch notes in `.agent/NOTES.md` preserving only active contracts.
3. **Perimeter:** Sync `.env.example`, `README.md`, and `README.pt-br.md` (following `readme-standard`) to the release tag.
4. **Reset:** Reset task numbering; promote next milestone to the active task; restore closing checklist in `TASK.md`.

## 8. Stack, Skills & Validation Contracts

### Stack
- **OS / shell:** `[Bash / PowerShell / Zsh]` — use this syntax in terminal commands.
- **Architecture:** `[modular monolith / microservices / event-driven]`.
- **Modules:** specify language, official package manager, frameworks, and linter per module.
- **Persistence / queues:** `[PostgreSQL / Redis / …]`.

### Docker
Allowed: `up -d`, `logs`, `build <svc>`, `restart`, `exec`, `down` (without `-v`). Prohibit `down -v`, `system prune`, `builder prune`, or `volume rm`.

### MCP (Model Context Protocol)
List project MCP servers or state `none`. Direct mutation in staging/production via MCP is prohibited without explicit user consent. NEVER log auth tokens.

### Skills
Read `.agent/skills/<name>/SKILL.md` when a task matches the skill domain.

| Skill | Trigger |
| :--- | :--- |
| `[skill-name]` | [Workflow trigger and scope (e.g., domain mutations, external sync)] |

### Validation Commands
Per service:
- Sync dependencies: `[npm install | poetry install | cargo fetch | go mod download]`
- Run tests: `[npm test | pytest | cargo test | go test ./...]` (Exit code MUST be 0)
- Lint / format: `[npm run lint | ruff check | cargo clippy | golangci-lint run]` (Exit code MUST be 0)
- Typecheck: `[npm run typecheck | mypy | tsc --noEmit]` (Exit code MUST be 0)
- Build: `[npm run build | cargo build | go build]` (Exit code MUST be 0)

During **Phase 00.1 (Bootstrap & Setup)**, configure the official, reproducible test harness and validation commands (e.g., `npm test` via `"test": "node --test"` or `"test": "vitest run"` in `package.json`, `pytest`, `cargo test`, or `go test ./...`). Adding new dependencies REQUIRES user approval.

## 9. Git & Commit Standards

- **Atomic Commits:** Each commit MUST represent a single logical change.
- **Conventional Commits:** MUST follow `<type>(<scope>): <summary in Technical English imperative>`.
  - `feat`: new feature with automated test
  - `fix`: bug fix with regression test
  - `refactor`: structural change preserving behavior
  - `test`: test suite addition/update
  - `chore`: maintenance, dependencies, configs
  - `docs`: documentation only
- **No Agent Attribution Trailers:** NEVER append `Co-Authored-By`, `Generated with ...`, or similar AI/agent attribution trailers to commit messages or PR descriptions.
- **Language Invariant:** Author all agent-facing directives, contracts, skills, and logs (`AGENTS.md`, `.agent/*`) in Technical English.
- **Safety:** Push only upon explicit user request; MUST NOT force-push (`--force`) to primary branches.

## 10. Contrast Pairs

Functions SHOULD remain concise (heuristic ≤ 50 lines of code; ~80 lines acceptable for linear DTO, query, or config mapping; refactor when > 100 lines or > 2–3 levels of indentation using early returns and guard clauses) with low cognitive complexity. Purely declarative constructs are exempt from arbitrary line limits. All errors MUST be handled explicitly with structured exceptions or result types.

### Code Structure
```typescript
// BAD: Deeply nested indentation and tangled logic
function processOrder(order: Order) {
  if (order.isValid) {
    if (order.hasItems) {
      if (order.isPaid) {
        return ship(order);
      }
    }
  }
}

// GOOD: Guard clauses, flat indentation, and early exit
function processOrder(order: Order) {
  if (!order.isValid) throw new ValidationError("Invalid order");
  if (!order.hasItems) throw new EmptyOrderError("Order has no items");
  if (!order.isPaid) throw new PaymentRequiredError("Order unpaid");

  return ship(order);
}
```

### Architectural Separation
```typescript
// BAD: Loose typing and business logic inside route handler
app.post("/users", async (req: any, res: any) => {
  const hash = crypto.createHash("sha256").update(req.body.password).digest("hex");
  await db.query("INSERT INTO users VALUES ($1)", [hash]);
  res.send({ status: "ok" });
});

// GOOD: Strictly typed contract and delegated service call
app.post("/users", async (req: Request<CreateUserDto>, res: Response<UserResponse>) => {
  const user = await userService.create(req.body);
  res.status(201).json(user);
});
```

### Test Harness Configuration
```typescript
// BAD: Inlining ad-hoc bundlers/eval or custom test runners to bypass a missing test harness
import esbuild from 'esbuild';
const code = fs.readFileSync('src/service.ts', 'utf8');
const transformed = esbuild.transformSync(code, { loader: 'ts' });
const mod = await import(`data:text/javascript;base64,${Buffer.from(transformed.code).toString('base64')}`);

// GOOD: Canonical test harness configured for the chosen stack in Phase 00.1 and executed directly
// Node: package.json { "scripts": { "test": "node --test" } } -> npm test
// Python: pyproject.toml [tool.pytest] -> pytest
// Rust: Cargo.toml -> cargo test
// Go: go.mod -> go test ./...
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
```

### In-Code Invariants
```typescript
// BAD: Restating trivial syntax or omitting critical non-obvious constraints
// Wait for sync then lock
await syncSession();
await lockResources();

// GOOD: In-code invariant explaining non-obvious architectural rationale and ordering constraint
// INVARIANT: Sequential await required; concurrent execution exhausts socket pool on upstream gateway (Issue #142)
await syncSession();
await lockResources();
```

### Commit Messages
```markdown
// BAD: Appending AI/agent attribution trailers to commit messages or PR descriptions
git commit -m "feat(auth): add session refresh" -m "Co-Authored-By: <Agent> <noreply@example.com>"
// Or PR body containing: "Generated with <Agent>"

// GOOD: Clean commit message and PR description without attribution trailers
git commit -m "feat(auth): add session refresh"
```

### Task Tracking (Tier 1 vs Tier 2)
```markdown
// BAD: Orchestration ceremony inside the interactive checklist
### [08.2] Add deals schema
- Status: APPROVED | Type: code | Read: .agent/scratch/specs/08-02.md | Paths: prisma/schema.prisma | Verify: npm test

// GOOD: Lean Tier 1 checklist; micro-contract (files_read / files_edit / verify) lives in .harness/queue/08-02.yaml for dev-harness
### [08.2] Add deals schema
Objective: persist deals with a versioned migration.
- [ ] Add `Deal` model and migration
- [ ] Add repository tests (`npm test` exits 0)
```

---

