# Workflow 통합 판정·남은 적용 조건

> 2026-11-15: ①~④의 동작 원칙은 [ADR-080 채택 정책 연결](workflow-policy-decisions.md)이 우선한다.
> 아래 통합 기술 검토/과거 미채택 표기와 실제 WR/WF gate 증적은 별도이며 전체 Workflow 구현을 완료한 것은 아니다.


상태: **구현 전 통합 리뷰**. Go `aa1199e97fd7d03ee97fa32017afe1163515d431`, Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` 기준이다.
[Domain/Use Case](workflow/README.md) → [Context WP 후보](workflow-contract-review.md) →
[삭제 저장](workflow-deletion-storage/README.md)·[재처리 저장](workflow-reprocessing-storage/README.md) →
[소비자 Port/SQL](workflow-persistence/README.md) 순서로 읽고 [리뷰 기록](../../engineering/WORKFLOW_PERSISTENCE_INTEGRATED_REVIEW.md)에서 실제 검사/미실행을 확인한다.

## 판정의 의미

독립 Go·동일 PostgreSQL의 TR만 인계·Core TR writer 중단·Core/향후 Gateway HTTP 중계·Python 계산은 기존 결정이다.
Module First/nested internal·Record Guard·Tx-bound capability·신규 Aggregate Snowflake/legacy ID 보존·C/Q/Result/API 분리·작은 consumer 능력도 유지한다.
Workflow는 Application 조율자이며 별도 Aggregate·진행 상태/table/engine을 소유하지 않는다. Record는 Analysis를 import하지 않는다.

| 표기 | 의미 |
|---|---|
| 기존 결정 | 채택된 서비스/계층·원자성/불변식 유지. 업무 구현/검증 완료와는 별개 |
| 기술 우선안 | 실제 Go consumer·binding·물리 SQL/성능/경합·이력 증거가 필요한 구현 방향 |
| 제품 미채택 | Context WP/AP/LP·ADR-073/079/삭제 control 등의 DRAFT. merge/CI로 채택되지 않음 |
| 증적 대기 | 실제 authority·Compute/backend·운영 데이터/인계 사실 없이는 닫을 수 없는 조건 |

## WT-T01~08

| ID | 통합 판정 | 상태·남은 조건 |
|---|---|---|
| WT-T01 | request/logical/full binding·접수 outcome·원 response-kind/Run receipt 분리 | 기존 멱등 불변식 유지·WP01~03 exact schema/hash/consumer 미채택 |
| WT-T02 | count·논리 closure·실행 workset/checklist origin 분리 | 기술 우선안·private/provenance membership·capture/보존/legacy 증거 필요 |
| WT-T03 | queue claim·현재 control·item proof·late effect 보완·새 remediation | 기술 우선안·carrier/overlap/실제 부재·운영 profile gate |
| WT-T04 | child intent/BindOnce·stable private source·parent/child lease/준비 receipt | 기술 우선안·WP04/지원 Compute·private FK/input/수명 gate |
| WT-T05 | 동일 실제 Tx·전체 writer 상대 순서·typed CAS/constraint | ADR-0001 유지·추가 rank/물리 FK/unique·경합/plan 증적 대기 |
| WT-T06 | requested children·lineage/pair/logical success·ACK decision 원자 공개 | 기존 원자성 유지·latest 정책/receipt 보존·ADR-073 미채택 |
| WT-T07 | 취소/실패·UNKNOWN·cleanup·ACK 전달/실제 부재 구분 | 기존 불변식 유지·AP05/Analytics absence/late write·예산 gate |
| WT-T08 | 현재 authority·safe 오류/trace·lossless 인계·명시 구현 범위 | 기존 계층 규칙 유지·ingress/Member 선형화·운영/실제 수용 대기 |

### WT-T01 — identity와 outcome

public key·logical hash·child/Compute create/grant/ACK key를 합치지 않는다. 원 source/output/publish가 다른 같은 logical hash는
full binding으로 판정하고 Revision 재라벨/hash root 변경으로 우회하지 않는다. ordinary replay와 explicit retry/Worker 재개를 구분한다.
WP02 채택 시 durable rejection은 nil callback error의 decision으로 commit한 뒤 safe business 오류로 변환한다.
실제 Guard/SQL/commit UNKNOWN은 기록한 rejection처럼 응답하지 않는다. Application이 HTTP status/header를 소유하지 않고
원 response-kind·failure 의미/contract profile로 inbound가 원 202 또는 동기 오류를 재현한다. 현재 request/오류 Run 연결은 별도 Context gate다.

### WT-T02 — inventory와 원본 의미

request-time count는 실행 task 수가 아니며 공개 일곱 count·원 snapshot/checklist 의미를 보존한다.
상태 변경 뒤 ACTIVE-only·단일 Session FK·private 제외·미구현 Analysis 0으로 원 범위를 축소하지 않는다.
같은 parent fence 아래 closure 복구 근거를 확보하고 늦은 job ID는 원 intent/workset에 보완한다. 원 count를 증가/새 시점 snapshot으로 바꾸지 않는다.
bounded DB/page는 heap 전량 적재를 피하는 방향이며 짧은 Tx/낮은 비용을 실측 없이 보장하지 않는다. LEGACY_PARTIAL/default 0은 복구 자료다.

### WT-T03 — 현재 control과 proof

claim은 queue-only commit, plan/finish는 새 parent-first Tx다. old epoch/lease가 새 저장 권한을 얻지 않는다.
늦은 effect 관측은 fresh control 담당자가 원 intent/coverage를 검증해 수용하고 정상 admission/공개는 계속 차단한다.
Root 없는 status/replay와 mutation의 current control을 구분한다. carrier·Session 0개/overlap·proof 공유는 보존 관계/실제 공통 잠금을 검증해야 한다.
FAILED는 원 terminal 이력, remediation은 같은 범위의 새 복구 요청이다. parent와 child의 count/세대/lease를 덮거나 서로 완료를 기다리게 하지 않는다.

### WT-T04 — private 준비

accepted Session/createdRevision·ordinary NormalizationRun 소속 규칙을 유지한다. child purpose/namespace/Compute 지원은 아직 정책/구현 gate다.
private R2는 Record 목적 제한 source capability로 A2에 전달하고 같은 ID/input/hash·sealed/verified incarnation을 최종 공개까지 유지한다.
준비 완료 receipt는 lease가 아니다. parent current claim과 module prepared binding을 검증하며 해제된 child lease를 계속 요구하지 않는다.
일반 Reader에 staging bool·일반 admission/publish 우회·가짜 Session/ID 재할당으로 private FK를 해결하지 않는다.

### WT-T05 — Tx/graph와 오류

Record/Analysis는 같은 pool의 동일 실제 Tx에 참여하고 모듈별 자기 SQL만 수행한다. 작은 consumer interface/함수·typed receipt/오류를 사용한다.
P02 Aggregate Store는 내부용이다. 공개 모듈 contract에 Domain/SQL row·pgx.Tx/기술 Scope·HTTP DTO를 노출하지 않는다.
namespace→carrier/parent→기존 NormalizationRun→logical→ReprocessingRun→AnalysisRun→Dispatch→삭제 control→후속 row의
합성 graph는 기술 후보이며 모든 writer/암묵 FK/unique/trigger/cascade·같은 물리 row 별칭을 실제 SQL로 검증해야 한다.
부분 DML 뒤 0건/false를 정상 receipt로 삼키지 않는다. current version과 원 epoch/intent·post-lock 시각을 함께 확인한다.
raw driver/SDK 오류는 경계에서 안전한 의미로 변환하고 public 원인 chain에 붙이지 않는다. missing/closed/foreign/nested Tx에 pool fallback은 없다.

### WT-T06 — final decision과 delivery

요청한 산출물·Run/Dispatch·lineage/difference·허용 pair·parent COMPLETED/logical success·각 disposition/ACK는 같은 commit이다.
다른 정상 작업의 후속 latest 변경·ACK 재전송 횟수/전달 row 정리는 과거 publication을 변경하지 않는다.
Existing/UNKNOWN 복구는 불변 decision·ACK binding과 원 결과를 확인한다. 현재 pointer/delivery 상태만으로 과거 성공/실패를 결정하지 않는다.
필요 proof가 소실되면 임의 성공이 아니라 보존/인계 복구 gate다. durable receipt 수명을 실제 request/삭제/backup 정책과 맞춰야 한다.
나중의 삭제/정상 Guard 차단도 과거 abort 증거가 아니다. 원 decision reconciliation은 새 발행과 다른 권한 있는 control 경로로 검증한다.
Ledger-only latest·다른 source A2·동시 writer 승자는 미확정이며 내부 version CAS가 정책을 대신하지 않는다.

### WT-T07 — lifecycle

Raw-only는 retained Ledger/Analysis 보존이다. sourceDeletionGeneration과 현재 Raw/Book scope 숫자를 섞지 않는다.
normal FAILED/CANCELLED·cancel 202·404/TTL·ACK 204는 새 stale ACK 권한/전체 runtime 부재가 아니다.
prepare≠PERSISTED·고정 body/key의 commit 뒤 재전송을 유지한다. UNKNOWN 해소 전 private 자원을 orphan purge/새 attempt로 바꾸지 않는다.
ADR-073 창/reserve/custody·새 오류/예산은 미채택이다. Normalization actual-absence 계약을 Analytics에 복제하지 않는다.
shared adoption/cleanup reservation·backend incarnation/late write·worker join/재시작을 실제 증거로 검증해야 한다.

### WT-T08 — 권위·인계

service 인증 AND 서명 사용자 위임·현재 Member authority·Go owner/Guard·Worker/operator control 권한을 분리한다.
struct/owner ID·분리 서비스 간 DB Tx만으로 Member 변경과 Go commit의 선형화를 증명하지 않는다.
request Context/JWT를 durable Worker에 저장하지 않으며 browser abort는 explicit 취소가 아니다. trace/log는 allowlist metadata만 포함한다.
Core TR writer 중단·TR만 동일 DB 인계를 유지한다. 원 ID/hash/정확 JSON/금액/시각·원 count/checklist/receipt/UNKNOWN·DB history/backup restore가 필요하다.
새 migration 재실행/자동 baseline·UUID→Snowflake 변환·Core/Compute 소유 table 직접 수정은 하지 않는다.

## 닫을 조건과 다음 범위

1. WF/WR-G01~03·07의 outputs/실패 receipt/retry/child·Core→Go HTTP/DTO/authority 후보를 Context에서 구체화하고 채택 범위를 리뷰한다.
2. private ID/FK·latest 정책·결과 수명·Analytics 삭제/control 등 제품/환경 gate와 Go 내부에서 독립 검증할 기술 항목을 구분한다.
3. 명시한 구현 범위 안에서 기존 Acceptance/기술 계획을 실제 SQL/HTTP·경합/UNKNOWN·부하 fixture로 검증한다.
4. 최신 snapshot/consumer·DB 이력/단일 writer/backup 복구·운영 증거로 적용을 판정한다.

이번은 설계 정합성 완료 범위이며 전체 제품 채택/구현 준비 완료 선언이 아니다.
[Workflow HTTP/DTO 후보](workflow-http-dto-review.md)에 기존 삭제 registry·재처리 request/response/receipt/권위 후보를 연결했다.
후속 [OpenAPI 후보 연결](workflow-openapi-review.md)은 Context 8개 operation의 정적 shape·원 receipt/권위·private projection을 연결한다.
후속 [consumer 통합 판정](workflow-consumer-review.md)·[기록](../../engineering/WORKFLOW_CONSUMER_REVIEW.md)은 선언/실제 source·legacy/원 receipt·
불명 pin·Web 중계·child projection 차이를 연결한다. 후속 [① identity/hash 논의](workflow-identity-policy-review.md)·[기록](../../engineering/WORKFLOW_IDENTITY_POLICY_REVIEW.md)은
검증 Member owner·신규 문자열/null 후보·legacy key/profile과 cross-profile 중복 방지 조건을 연결한다.
①은 미채택이며 ② binding·③ receipt·④ source pin은 뒤 논의다.
WT-T01~08·WF/WR gate의 의미/실행 수용은 닫지 않는다.


## 순차 정책 통합 결정표

[①~④ 통합 권고](workflow-policy-decisions.md)·[기록](../../engineering/WORKFLOW_POLICY_DECISIONS_REVIEW.md)은
설계 채택 권고/조건부 보완/보류를 나누고 request intent/facts·No-Run 수명/variant·FAILED 수렴을 함께 결정할 조건으로 연결한다.
실제 채택은 하지 않았고 WT-T01~08·WR/WF 수용 gate도 닫지 않는다. 제품 결정→계약/예제→consumer/legacy→snapshot/sync→명시 구현/수용 순서다.
