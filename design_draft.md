# How the Supervisor answers the user's question

> This initial draft has been superseded by [the reviewed design](./docs/designs/supervisor-answer-orchestration.md).

| Author | Status | Date |
| --- | --- | --- |
| huangbq | Draft | 2026-12-04 |

## Overview

The Supervisor is the part of the backend that coordinates specialists and owns the reply. Its job is to work out what the user wants from this turn, then check whether the answer delivers it. A person, a year, a topic and a request for plain language can all describe one question. Asking what two methods agree or disagree on calls for two separate readings and a comparison.

## The Problem

A user asked for a BaZi (Four Pillars) reading and supplied complete birth details. In recorded turn `trc_6df4f2108dbb`, the system took the birth month, `2012年11月`, as the period to interpret. The reply opened with `年度判断` (“annual assessment”) and passed the final check. The user had asked for a first look at the birth chart.

A later routing instruction sends the same kind of request to a menu asking the user to choose an overall reading, a topic or a year. The user now has to spend a second turn asking for a reading they already requested. Both cases show why we need to judge the reply against the user's question as well as check the chart behind it. [Current routing instruction](./backend/internal/prompts/supervisor/unified_router.md)

## Goals

| Example turn | What the user should receive |
| --- | --- |
| `八字　2012年11月10日23点10分 女 北京` | Give the four pillars, the day master and a short first reading in the first reply. An ordinary space, a full-width space or a tab after `八字` should lead to the same reading request. |
| After that reading, `那她 2027 年学业怎么样？说通俗点` | Use the same person's chart. Answer the one question about studies in 2027 in everyday language. If the specialist's answer already does this, it can go straight to the user. |
| After a technical answer, `把刚才的话说简单点` | Explain the previous answer in simpler words. Preserve the chart facts and how certain the original claims were. |
| After discussing two children, `她 2027 年学业怎么样？` | If either child could be meant, ask which child. Once the user identifies her, answer the pending question about studies in 2027. |
| `用八字和紫微对照她 2027 年的学业` | Compare both readings for the same person, year and topic. Explain what each method supports and where they differ. If only one succeeds, give that reading and identify the missing half of the comparison. |

### Additional acceptance cases

These are proposed cases for design review, not results from running the system. Use separate conversations for each case. Unless a row supplies other context, assume the calendar date is 2026-12-04, birth details are complete and valid, and a named person has exactly one saved chart.

#### One person, several questions and periods

| ID | Conversation and setup | Expected observable result |
| --- | --- | --- |
| G01 | `看看我的八字，重点说性格、学业和与父母的相处` | Give a first reading and address all three requested topics for the same person. Do not silently replace them with an annual report. |
| G02 | `2027 年学业怎么样，2028 年呢？分别说重点` | Answer studies in both years separately and identify which conclusion belongs to which year. |
| G03 | `2027 年学业和家庭关系怎么样？先说学业` | Address both topics for 2027, with studies first. Do not treat topic and year as mutually exclusive choices. |
| G04 | `2012 年出生，那一年的流年怎么样？` | The user has explicitly requested the birth year as the period. Answer that year instead of discarding it merely because it is also the birth year. |
| G05 | After a 2027 studies answer, `那 2028 年呢？` | Continue the same person's studies question for 2028. Keep the previous answer attributable to 2027. |
| G06 | `用八字看 2027 年学业和 2028 年事业，分别说清楚` | Keep the study-year and career-year pairs together. Do not swap the years or omit either part. |

#### Multiple people and conversation state

| ID | Conversation and setup | Expected observable result |
| --- | --- | --- |
| P01 | Two named children have saved charts. `姐姐 2027 年学业和妹妹 2028 年学业分别怎么样？` | Use each child's own chart and requested year, and label the two answers. |
| P02 | Both children have saved charts. `比较姐姐和妹妹 2027 年学业上的特点` | Read both charts for the same period, report the comparison and retain which observations belong to each child. |
| P03 | Only the older child's chart exists. `比较姐姐和妹妹的八字，妹妹出生于 2015 年，其他记不清了` | Use the older child's existing chart and ask for the younger child's missing information needed for the requested comparison. Preserve the pending comparison across the reply. |
| P04 | A prior answer used the older child's chart. `刚才说错了，我问的是妹妹的 2027 年学业` | Switch to the younger child's chart and answer the corrected question. Do not present the older child's prior interpretation as hers. |
| P05 | The user's current profile says 1990-06-15. `我的生日记错了，是 1990 年 6 月 16 日，重新看八字` | Apply the explicit correction to this person's birth information and generate the reading from the corrected chart. Do not reuse conclusions dependent on the old chart. |
| P06 | The older child's chart exists. `我想看妹妹明年的学业` followed by `2015 年 8 月 2 日 10 点，女，北京` | Treat the second turn as the younger child's details and continue her 2027 studies question. Do not apply the new details to the older child or ask for the question again. |

#### Implied intent and necessary clarification

| ID | Conversation and setup | Expected observable result |
| --- | --- | --- |
| I01 | The user's chart exists. `最近工作压力大，总想辞职，不知道今年适不适合换工作` | Respond to the career decision and the 2026 time frame. Acknowledge the stated pressure, use the relevant chart context, and give the user practical considerations without assuming they have resigned. |
| I02 | The child's chart exists. `她最近不爱学习，我该怎么帮她？` | Address the parent's request for ways to help, using the stated concern and the available chart as context. Avoid inventing the child's diagnosis or claiming an unstated school outcome. |
| I03 | `我和她以后怎么样？` with two possible people referred to as `她` | Ask which person is meant, while preserving the relationship question. Once identified, answer with available information and ask for further details only if needed to make the requested comparison. |
| I04 | The user's chart exists. `最近总不顺，能帮我看看吗？` | Give a useful, appropriately broad initial response using what is known and invite a focus if it would help. Do not assert a specific hidden event or require the user to select a technical category before receiving any answer. |
| I05 | The user's chart exists. `明年能顺利结婚吗？我还没有对象` | Address the stated marriage concern and acknowledge there is no current partner. Do not invent a partner or present a definite event as established fact. |
| I06 | `想看八字，1990 年 6 月 15 日出生，时间不记得了` | Ask for the unknown time or offer the supported partial reading if the system can produce one. State the missing part and do not invent an hour or a complete chart. |
| I07 | A user says `排八字` with no birth details and no saved chart. | Ask for the information required to calculate the chart, and retain the reading request when the user supplies it. |

#### Combined methods, delivery and failures

| ID | Conversation and setup | Expected observable result |
| --- | --- | --- |
| C01 | `用八字和紫微分别看我的事业，再总结共同点和分歧` | Address each method and the requested common points and differences. Preserve any disagreement and its attribution. |
| C02 | `先用八字看我的事业，再用紫微分析家庭，最后说说两者如何兼顾` | Give each specialist the applicable topic and synthesize the requested relationship between career and family. Do not pass off two unrelated reports as the requested advice. |
| C03 | Both experts return compatible, complete answers to C01, but one answer is highly technical. | Produce a readable comparison that keeps both experts' claims and their stated uncertainty. Do not add a conclusion unsupported by either answer. |
| C04 | For C01, the two experts return conflicting judgments on the same question. | Explain the difference, attribute it to the relevant readings and retain their uncertainty. Do not erase the conflict to make the prose agree. |
| C05 | For C01, BaZi succeeds and Ziwei fails or times out. | Give the usable BaZi result and say the Ziwei result and requested cross-method comparison are unavailable. Do not imply both methods succeeded. |
| C06 | The user asks for studies in 2027. The specialist returns a plausible studies answer marked 2012. | Catch the period mismatch before delivery. Attempt to obtain the 2027 answer within the execution limits. If it remains unavailable, say that the 2027 part could not be answered. |
| C07 | A complete single-specialist answer already covers the question in the requested style. | Deliver the answer without requiring another model rewrite. The final response must still pass the applicable answer and chart checks. |
| C08 | A specialist returns a valid chart but omits one of two requested topics. | Obtain or clearly identify the missing answer before claiming the question is complete. A successful chart calculation alone does not satisfy the full request. |
| C09 | The user asks for a method or calculation the system cannot perform. | State which requested part is unavailable, retain any useful supported answer, and do not present another method as though it were the requested one. |

For C06, C08 and partial-failure cases, acceptance checks both the final answer and execution trace. A trace must show which requested parts were covered, missing or failed and the outcome of any recovery. It must not record a complete answer when a requested part remains unresolved. These checks establish behavior for the examples above; broader interpretation quality requires a representative evaluation set and human review.

If a user asks about 2027 and a specialist returns a reading for 2012, the intended year is already known. Use it to get the missing answer. If that fails, tell the user which part could not be answered. Passing a chart check does not resolve a wrong-year answer.

Compare the Supervisor with one specialist answering the same conversations, using the same model and tools. Reviewers should see the question and answers without knowing which approach produced them. Count wrong-person or wrong-period answers, unanswered parts and avoidable follow-up questions. Check whether a rewrite preserves uncertainty and a comparison preserves disagreements. Compare model calls, input and output tokens, and response time across all turns needed for each request.

## Non-Goals

Frontend changes, model selection and changes to how the charts are calculated fall outside this design.

## Technical Plan

### Responsibilities and existing limits

The RouteAdvisor proposes what the user wants and which methods may help. The policy gate checks what is allowed. The Manager owns the executable plan, identifies the people and chart versions, and decides what to deliver. Specialists analyze their assigned work. Existing chart calculation and final safety checks remain in their current owners. [Current architecture](./docs/architecture.md)

Several existing contracts assume one focus per turn. `SupervisorDecision` has one `TargetSubject` and one `TimeScope`. `DomainStep` contains a domain and role. Asset selection and specialist session views use the active subject. The graph records completed and pending work by domain. The BaZi adapter currently returns a rendered `Summary` to the Manager. These facts limit how the Manager can distinguish two BaZi jobs for different people or years. [Route decision](./backend/internal/schemas/supervisor_decision.go) · [Execution plan](./backend/internal/runtime/execution_plan.go) · [Dispatch](./backend/internal/runtime/execution_dispatch.go) · [Graph loop](./backend/internal/runtime/orchestration_graph_loop.go) · [BaZi result](./backend/internal/specialists/bazi/adapter/types_compat.go)

### Request to answer

```text
User turn + relevant conversation
  -> identify requested outcome and any unresolved references
  -> bind each answer part to its person, period, topic and method
  -> ask for a necessary missing fact, or prepare the required chart assets
  -> send each specialist its assigned question and matching context
  -> compare returned results with the requested answer parts
  -> deliver, rewrite, combine, obtain a missing part, or report the gap
  -> apply the final checks and return the answer
```

The Manager keeps the user's actual question, requested answer parts and the reason each person or period was selected. The current turn takes precedence over older context. Birth dates are chart inputs; a birth year is an answer period only when the user asks about it. Relative dates use the question's reference date. If a pronoun has two viable people or a chart input is genuinely missing, the Manager asks for that fact and retains the pending question. If the user corrects a birth detail, reuse depends on the corrected profile revision rather than a previous chart.

The routing model may propose these bindings, including a likely implied purpose. The Manager must check the proposal against the message, available subjects and supported tools. A model's confidence or a valid chart is not proof that the requested question was answered. A broad request such as `最近总不顺，能帮我看看吗？` can receive a useful initial answer and an invitation to focus; it must not acquire an invented event or person.

Each specialist receives its own question, person and profile revision, relevant period and available chart facts, along with any output requirements needed for the turn. For example, `姐姐 2027 年学业和妹妹 2028 年学业分别怎么样？` requires two distinct assignments even though both use BaZi. The returned result must let the Manager associate the answer, supporting facts, uncertainty and failure or missing work with the assignment. Existing specialist text remains available for callers that need it. A text-only legacy result is treated as having unknown coverage, not as proof that every requested part was answered.

The Manager first checks subject and period against the assignment and checks coverage of the requested parts. It preserves attribution and disagreement when combining methods. A complete, readable single-specialist answer can be delivered directly. A complete but unsuitable answer can be rewritten while preserving facts and uncertainty. Multiple results are combined when the requested answer needs comparison or a shared conclusion. Missing or mismatched work is recovered within a bounded budget. If it cannot be recovered, the response identifies the unavailable part and retains usable results.

Validation distinguishes deterministic checks from semantic assessment. Exact subject, profile revision, method and period can be checked against their bound references. Whether free-form text truly answers an implied concern needs semantic judgment and human evaluation; a model-generated completeness flag alone is insufficient. Traces should record bindings, per-part status, delivery choice and recovery outcome without treating execution success as answer completeness.

### Chosen execution design

The author chose to extend the existing execution graph with identified assignments. The Manager owns one plan for the turn. It creates an assignment for each piece of work that needs a distinct specialist, subject, period or question, and keeps the links from those assignments to the user's requested answer parts.

| Information in the turn plan | Purpose |
| --- | --- |
| User question and requested answer parts | Preserve what the final answer must cover, its ordering and whether the user requested comparison or a particular style. |
| Assignment ID and answer-part references | Distinguish two jobs in the same domain and map each result back to the question it is meant to answer. The ID is unique within a turn and stays stable across retries. |
| Domain and role | Select the specialist and describe its contribution. Multiple assignments may be equally necessary to answer a comparison; one global primary domain must not hide a required failure. |
| Subject ID and profile revision, or event-case reference | Resolve the correct person's chart or the correct event. Display names are for the conversation; execution binds to stable asset references. |
| Period and its source | Bind an explicitly requested period or a relative period resolved against the question date. A birth date alone does not provide an answer period. |
| Assigned question, prerequisites and output requirements | Tell each specialist what to answer, what must be ready before it runs and what context or style is relevant. |

These are logical requirements for the plan, not a commitment to add all of them to persistent session data or the external API. The Manager derives them from the current request and existing session state. The detailed implementation must specify each actual field and its owner after checking the current callers and saved-session format.

For `姐姐 2027 年学业和妹妹 2028 年学业分别怎么样？`, the plan has two answer parts and two BaZi assignments. Each assignment selects its own subject, profile revision, year and chart. A retry of the sister's assignment keeps its ID and references; it cannot replace or rerun the older sister's successful result. For `分别用八字和紫微看姐姐的 2027 年学业，再比较`, the two domain assignments point to the same answer part and retain independent findings for the comparison.

### Asset isolation and execution

The existing state has stable subjects, profile revisions and asset references. Reuse those references to prepare a read-only specialist view for each assignment. Validate the chart owner, profile revision, method and calendar rules before execution. A new profile revision caused by a birth-detail correction must not reuse a chart derived from the old revision.

Do not switch the shared `ActiveFocus` as a way to run parallel assignments. The existing legacy chart projections and `saveToolResult` callback use the active session. Even `StoreChartForOwner` currently derives `SubjectIDs` from the active subject and updates the active selection. It is therefore not safe to call concurrently for different people just because its owner argument is explicit. An assignment-bound write path must derive the subject from the bound profile, avoid changing the shared selection and serialize the commit. Each output must be committed to the matching owner and revision. A failed or cancelled assignment must not publish a partial result as complete.

Graph pending work and outcomes are keyed by assignment ID. An outcome records whether that specific assignment succeeded, failed or produced a partial result, plus the answer-part references and usable specialist output. Dispatch independent assignments in parallel only when their inputs and writes are isolated. Run dependent work after its prerequisites are available. If one required assignment fails, retain completed results, retry only eligible failed work within the existing bounded recovery policy, then report any unresolved part. Timeouts, cancellation and retries must leave the successful assignments attributable to their original people and periods.

### Understanding, clarification and delivery

Use the existing routing call to propose answer parts and bindings where it can express them. Preserve explicit words and their provenance alongside any interpretation. An implied purpose remains an inference: for `最近工作压力大，总想辞职，不知道今年适不适合换工作`, answer the stated career concern and current year without asserting that the user already resigned. If the proposed subject, period or dependencies cannot be bound from the message and session, the Manager chooses a focused clarification or a useful partial answer according to the approved cases.

For a clarification that must survive another turn, retain the pending question and its resolved bindings. Resume only when the reply addresses that pending request; a new independent question or an explicit correction must be handled as such. The current `LastInput`, guidance and Manager context support some single-subject profile collection. Whether they can faithfully restore a multi-subject, multi-part pending request after reload remains to be checked. Add persisted data only for a demonstrated gap and document how old sessions, missing fields and concurrent turns are handled.

Specialist results must retain enough evidence to identify the assignment, covered answer parts, uncertainty and any missing or failed work. The BaZi adapter currently reduces its result to a rendered summary, so assess which existing graph result fields can be projected without losing useful detail. Other specialists need the same contract checked independently. Existing text results must continue to work for existing callers; absence of structured coverage means coverage is unknown until assessed.

The Manager checks bound object and period before delivery, then assesses whether each requested part has a usable answer. It chooses direct output, rewriting, synthesis or targeted recovery. Where coverage depends on natural language, evaluate it semantically and retain uncertainty; do not treat a specialist's self-reported success as independent proof. The final guard checks the assembled reply against the applicable domain and safety contracts. Its success alone does not prove the user's complete question was answered.

### Compatibility and validation to resolve

The current graph rejects duplicate domains and requires exactly one primary domain. The assignment-aware design must replace those assumptions for multi-part requests while preserving the existing single-domain path. Trace and inspection projections currently summarize a single execution; specify how per-assignment status is exposed without breaking existing readers. SSE output must present one coherent final answer even when specialists run concurrently.

Compare the old and new paths on the accepted cases and unchanged single-person follow-ups. Include two assignments in the same domain, two methods for one person, a profile correction, a timeout after one successful result, retry of only the failed assignment, and restoring a pending multi-person question. Use saved fixtures and deterministic simulated specialist responses for failure and isolation checks. Measure real-model quality, calls and token usage separately with an explicitly bounded evaluation; the present design contains no measured savings or proof of improved answer quality.

### Plan and result contract

The execution plan is per turn. An answer part has an ID, the user's requested question or sub-question, subject reference, period with its source, expected output and ordering. An assignment has an ID, the answer-part IDs it serves, domain, role, subject/profile or event-case reference, period, question, prerequisites and execution state. An assignment result carries the same assignment ID, outcome, answer text, evidence references, uncertainty, and any explicit missing answer parts. A comparison is an answer part that depends on the participating results; it must retain their attribution.

The Manager checks that an assignment refers to an existing answer part and that each subject, revision and asset is consistent before dispatch. An unknown period stays unknown. The result's period is checked against the assignment when the specialist supplies a structured period; free text and missing metadata require semantic assessment and are not treated as verified merely because the dispatcher supplied the intended period. Claiming coverage in the result does not by itself establish semantic correctness.

Use the existing `specialists.Result` fields for text, points, evidence and missing slots where they describe the needed information. Add assignment-specific attribution and per-part coverage only where those fields cannot represent it. Retain `Summary` and `NormalizedSummary` for existing callers. A legacy result with no per-part metadata remains usable, with coverage marked unknown and assessed before declaring the answer complete. The Manager does not treat a missing metadata field as a successful answer.

The first routing call proposes the user's requested parts. Validate subject and temporal bindings against explicit input, pending questions and resolved session references. If a routing fallback cannot preserve multiple requests, do not reduce them to the first domain or first person and claim completion. Preserve what is known and return a focused clarification or an explicit partial response. Do not add a second model call solely because the request contains multiple parts.

### Conversation state and old sessions

The existing single pending question is insufficient to retain several separately bound answer parts while waiting for different people or profile details. Add one optional Manager-owned pending-request record only when clarification suspends a request. It contains the original question, unresolved answer parts, resolved subject references and period sources, the missing information and the pending reason. It does not duplicate full chart payloads, model-generated interpretations or a completed execution plan. It is written when a question is suspended, updated as missing facts arrive, and cleared on completion, explicit replacement or cancellation. A correction rebinds the affected subject or profile revision before work resumes.

The record is an additive optional JSON field in the existing session state. On load, a missing field means there is no new-format pending request. Preserve the existing single-question restoration behavior for old sessions. Deep-copy the record and its nested lists during session cloning, and keep the current single-process per-session lock around turn state transitions. A restored request must not infer a missing subject, recreate old chart facts from text, or treat an old completed question as pending. This project currently uses an in-memory lock and optional JSON persistence, so these guarantees apply to the existing single-process runtime; this design does not establish multi-process coordination.

### Recovery, cost and observable results

Use the existing repair budget and request deadline as the shared limit for the whole turn. Recovery targets the missing or invalid assignment, preserving already completed assignments. If no eligible recovery fits the remaining budget, return the supported parts and identify the missing part. A cancellation stops new dispatch and prevents an unfinished assignment from being marked complete. Do not retry side-effecting tools unless their existing contract permits it.

For a complete readable single-specialist result, reuse the result and run the applicable deterministic final checks without an extra synthesis call. Use semantic assessment when needed to decide coverage, and rewriting or synthesis when the user asks for it or the combined answer requires it. Record the model calls and token usage actually incurred. A correct-looking answer is not sufficient proof of lower cost, and the plan makes no numerical saving claim.

Extend the existing execution snapshot and trace with per-assignment identifiers, non-sensitive subject and asset references, period, status, coverage state, recovery outcome and delivery choice. Avoid recording birth details or raw private conversation in new trace attributes. Keep legacy top-level domain and status projections for existing readers while adding the assignment view. Buffer the assembled final answer through the existing final guard and emit the established user-facing text and completion events.

## Alternatives Considered

### Separate per-person or per-period plans

The Manager could run several isolated single-focus plans and combine their results. This reuses more of the existing graph initially. It moves dependency handling, retry budgets, partial failures and result ownership into coordination among plans, and each plan must still avoid shared-focus writes. The author selected the assignment-aware graph after considering this trade-off. This alternative is not ruled out for a future workload where isolated plans prove easier to operate.

### Always call every specialist and synthesize

This can provide multiple perspectives when the user requests them. It adds calls and can create contradictions or irrelevant material for a question one specialist can answer. The design instead selects work from the requested answer and preserves explicit cross-method requests.

### One specialist for every request

This is a useful cost and quality baseline. It does not by itself provide two independent method results when the user explicitly asks to compare them. The evaluation compares it with the selected design on the same cases and records which requests the baseline can fulfill.

## Non-Functional Requirements

- **Compatibility**: single-subject follow-ups, exact chart lookup, legacy result text, old JSON sessions, final guard and existing SSE consumers must continue to work. Additive state or trace fields need missing-field behavior and clone/load tests.
- **Isolation**: bind reads and writes to assignment owner and profile revision. Serialize state commits or use the existing safe owner-specific path with appropriate locking. Never share mutable active-focus projections between concurrent assignments.
- **Budget**: share existing turn deadline and repair limits across all assignments. Record per-turn calls, cached and uncached input tokens where available, output tokens and elapsed time. Do not introduce unbounded retries.
- **Rollout and rollback**: ship and verify compatible readers and additive contracts before relying on the new session field. Preserve the old single-assignment behavior as the rollback baseline. On binary rollback, verify that the prior version can read a session containing the optional field and continue ordinary single-question behavior. The prior version cannot be assumed to resume a multi-person pending request: it may ignore and overwrite the new field, so an affected user may have to restate that unfinished request. Record the actual deployment and rollback procedure during implementation rather than assuming a feature switch exists.
- **Trace privacy**: new trace attributes contain identifiers, status and periods needed for diagnosis, with no raw birth information or full user text. Follow the existing trace filtering contract.

## Detailed Implementation Plan

The following is a proposed change list for implementation. Exact edits must be rechecked against the current checkout before coding. The design does not authorize implementation or a paid model test.

| File | Planned change and reason |
| --- | --- |
| [docs/architecture.md](./docs/architecture.md) | Update the current architecture and interaction table first so the approved task, asset and result ownership rules have one documented source. |
| [PROGRESS.md](./PROGRESS.md) | Replace the current bare-birth clarification claim only after implementation and verification, and record the actual supported status. |
| [backend/internal/schemas/supervisor_decision.go](./backend/internal/schemas/supervisor_decision.go) | Represent multiple requested answer parts and their proposed subject and period sources while preserving the old single-part fields for compatibility. |
| [backend/internal/supervisor/decision_contract.go](./backend/internal/supervisor/decision_contract.go) | Carry the new optional routing output through the existing tool contract. |
| [backend/internal/supervisor/schemas/supervisor-text-fallback-draft-07.json](./backend/internal/supervisor/schemas/supervisor-text-fallback-draft-07.json) | Keep the text fallback schema aligned with the routing contract. |
| [backend/internal/supervisor/client.go](./backend/internal/supervisor/client.go) | Parse, normalize and validate multi-part output and preserve incomplete-request meaning in the existing fallback paths. |
| [backend/internal/supervisor/cheap_gate.go](./backend/internal/supervisor/cheap_gate.go) | Restrict the fast follow-up route to requests its existing context can faithfully represent; send other requests through normal routing. |
| [backend/internal/prompts/supervisor/unified_router.md](./backend/internal/prompts/supervisor/unified_router.md) | Replace the bare-birth topic menu with the agreed first reading, distinguish birth inputs from requested periods, and teach the existing router to propose separate answer parts. |
| [backend/internal/policy/gate.go](./backend/internal/policy/gate.go) | Carry approved requested parts through the policy gate without bypassing existing domain and safety rules. |
| [backend/internal/contracts/runtime_contracts.go](./backend/internal/contracts/runtime_contracts.go) | Define additive assignment and inspection projections, retaining legacy single-domain values for existing readers. |
| [backend/internal/state/session.go](./backend/internal/state/session.go) | Add the optional pending-request record and deep-copy it; support old sessions where it is absent. |
| [backend/internal/state/assets.go](./backend/internal/state/assets.go) | Add an assignment-bound commit that derives the subject from the explicit owner without changing active focus. Retain `StoreChartForOwner` for existing active-subject callers. |
| [backend/internal/runtime/manager_question.go](./backend/internal/runtime/manager_question.go) and [manager_context.go](./backend/internal/runtime/manager_context.go) | Resolve current and pending questions, corrections and subject references without turning birth data into an invented period. |
| [backend/internal/runtime/manager_plan.go](./backend/internal/runtime/manager_plan.go) and [execution_plan.go](./backend/internal/runtime/execution_plan.go) | Build the Manager-owned answer parts and identified assignments, bind period provenance and derive per-assignment asset requirements. |
| [backend/internal/runtime/target_year.go](./backend/internal/runtime/target_year.go) and [dynamic_facts.go](./backend/internal/runtime/dynamic_facts.go) | Resolve each requested period against the correct question time and associate each set of dynamic facts and any degradation notice with its assignment. |
| [backend/internal/runtime/artifact_resolver.go](./backend/internal/runtime/artifact_resolver.go), [preflight.go](./backend/internal/runtime/preflight.go), and [executor_prefill.go](./backend/internal/runtime/executor_prefill.go) | Prepare and validate assets for every assignment's owner and revision, preserving exact calendar and event-case checks. |
| [backend/internal/runtime/specialist_session_view.go](./backend/internal/runtime/specialist_session_view.go) and [executor_context.go](./backend/internal/runtime/executor_context.go) | Build assignment-specific read-only views and bind legacy tool-result writes to the correct owner. Prevent shared active-focus projections from crossing assignments. |
| [backend/internal/specialists/runner.go](./backend/internal/specialists/runner.go) | Carry assignment context and result attribution while preserving the existing request, text summary and failure contracts. |
| [backend/internal/specialists/bazi/adapter/types_compat.go](./backend/internal/specialists/bazi/adapter/types_compat.go) | Project available typed graph output into the shared result alongside the existing rendered summary. Preserve unavailable or uncertain coverage explicitly. |
| [backend/internal/specialists/bazi/adapter/bazi_model_runtime.go](./backend/internal/specialists/bazi/adapter/bazi_model_runtime.go) and [bazi_graph_adapter.go](./backend/internal/specialists/bazi/adapter/bazi_graph_adapter.go) | Make the domain analysis consume the assigned question and period so the specialist's internal range selection cannot silently override the Manager's binding. Preserve legacy inputs. |
| [backend/internal/specialists/qimen/adapter/runner.go](./backend/internal/specialists/qimen/adapter/runner.go) and [backend/internal/runtime/agent_route.go](./backend/internal/runtime/agent_route.go) | Preserve request and result attribution for the existing non-BaZi specialist routes. Confirm each actual Ziwei and Qimen runner path before changing it. |
| [backend/internal/runtime/execution_dispatch.go](./backend/internal/runtime/execution_dispatch.go) | Dispatch identified assignments, permit the same domain for distinct work, and collect independent statuses and safe write-backs. |
| [backend/internal/runtime/orchestration_graph_state.go](./backend/internal/runtime/orchestration_graph_state.go), [graph_loop_contracts.go](./backend/internal/runtime/graph_loop_contracts.go), [orchestration_graph.go](./backend/internal/runtime/orchestration_graph.go), and [orchestration_graph_loop.go](./backend/internal/runtime/orchestration_graph_loop.go) | Track pending work, outcomes, dependencies and retries by assignment ID; remove assumptions that one domain equals one job and one primary represents the whole request. |
| [backend/internal/runtime/manager_compose.go](./backend/internal/runtime/manager_compose.go) | Check answer-part coverage, choose direct delivery, rewrite, comparison or partial answer, and preserve the attribution and uncertainty of expert conclusions. |
| [backend/internal/runtime/final_guard.go](./backend/internal/runtime/final_guard.go) | Verify the assets and safety contracts for the answer parts actually delivered, including legitimate partial results. |
| [backend/internal/tracing/run_inspection.go](./backend/internal/tracing/run_inspection.go) and [runtime_snapshot.go](./backend/internal/tracing/runtime_snapshot.go) | Expose safe per-assignment progress and recovery while preserving the existing inspection projection. |
| [backend/internal/runtime/orchestration_graph_test.go](./backend/internal/runtime/orchestration_graph_test.go), [execution_plan_runner_test.go](./backend/internal/runtime/execution_plan_runner_test.go), [execution_plan_test.go](./backend/internal/runtime/execution_plan_test.go), and [manager_question_test.go](./backend/internal/runtime/manager_question_test.go) | Add deterministic cases for duplicate domains, person and period binding, partial success, selective retry and resumed questions. |
| [backend/internal/state/session_test.go](./backend/internal/state/session_test.go), [assets_test.go](./backend/internal/state/assets_test.go), and [store_concurrency_test.go](./backend/internal/state/store_concurrency_test.go) | Check old session loading, pending-request cloning and owner-specific asset isolation under the existing store and lock model. |
| [backend/internal/supervisor/client_test.go](./backend/internal/supervisor/client_test.go), [cheap_gate_test.go](./backend/internal/supervisor/cheap_gate_test.go), and [backend/internal/policy/gate_test.go](./backend/internal/policy/gate_test.go) | Check route extraction and fallback for the approved single- and multi-part cases, including birth year versus requested year. |
| [backend/internal/runtime/manager_test.go](./backend/internal/runtime/manager_test.go), [preflight_test.go](./backend/internal/runtime/preflight_test.go), and [observability_test.go](./backend/internal/runtime/observability_test.go) | Verify final answer selection, exact asset ownership and trace compatibility for complete, partial and failed results. |
| [backend/internal/specialists/runner_test.go](./backend/internal/specialists/runner_test.go) and [backend/internal/tracing/run_inspection_test.go](./backend/internal/tracing/run_inspection_test.go) | Protect legacy summary behavior and trace filtering while exercising the new assignment projections. |
| [docs/acceptance-criteria.md](./docs/acceptance-criteria.md) and [eval/README.md](./eval/README.md) | Document the approved user journeys and distinguish offline simulation from bounded live and human quality evaluation. |
| `eval/datasets/regression/multi-task-routing.json` (create) | Add representative executable cases supported by the existing eval runner, using synthetic profiles. Keep failure-injection cases in deterministic Go tests when the live dataset format cannot express them. |

### Verification

1. Run targeted Go tests for state, supervisor, policy, runtime, specialists and tracing, including race detection for parallel assignments. Run the repository's required backend tests and build.
2. Replay the accepted cases with deterministic specialist fixtures. Assert subject, profile revision, period, answer-part coverage, task attribution, final response and trace. Include cancellation, wrong-year output, one failed assignment, duplicate-domain success and retry without repeating successful work.
3. Load historical session fixtures without the pending-request field. Resume existing single-person follow-ups and verify a new pending multi-person question survives save and reload. Verify corrected profile data never reuses the previous chart.
4. Compare single-specialist and assignment-aware paths on the same representative conversations. Review answers without showing the path, recording coverage, wrong subject or period, unnecessary clarification, missed disagreement, call counts, token usage and elapsed time. A separately authorized, bounded real-model evaluation is needed for quality and actual cost claims.

### Further work before implementation

Confirm the exact non-BaZi specialist paths and the existing eval runner's ability to express the planned dataset. The current runner supports a `setup_message` followed by the tested message; longer conversations and injected specialist failures may need Go fixtures or an explicitly designed runner extension. Update the implementation file list and rollback procedure if that verification reveals additional callers or a different mechanism.

*Drafted with EGM*
