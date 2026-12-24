# D8 — 분석 입력 artifact의 저장·grant 교환·정리

상태: **설계 결정 문서**(2026-12-23). 코드·migration·설정·Main 연결을 바꾸지 않았고 어떤 정책도 채택하지 않는다.
아래 권장안은 제안이며, 제품 계약(공개 wire·ADR)을 바꿔야 하는 항목은 [Context에서 먼저 정할 것](#context에서-먼저-정할-것)으로 표시했다.
[첫 단위 문서의 D8](../analysis-first-unit.md#미결-결정)을 상세화하고 D9([준비 기한·lease·재시도](preparation-deadline-and-leases.md))와
한 쌍으로 읽는다. [Worker 명세](README.md)의 AW02·AW03·AW10 후보를 이 두 결정으로 좁힌다.

대조한 source: Go `f2d7a63`, Context `29f222f`(`origin/main`을 `git show`로 읽음, 로컬 checkout은 수정하지 않았다), Core `a9a5ff4`,
Compute `676c608`. 서비스나 test를 실행하지 않고 source와 문서를 읽었다.

후속(2026-12-23): Context [ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md)가
C1~C6을 정했다(context#119·#120·#121·#122). 이 문서의 해당 부분을 그 결정으로 고쳤다. 정해진 것은 정책과 wire이며 Go·Compute의
구현과 실제 수용은 별개다.

후속(2026-12-23): D8-1~4·6의 저장 부분(U1)은 [격리 구현](../../../engineering/ANALYSIS_INPUT_STORE_VERIFICATION.md)했다. 구현에서 정한 것은
[U1에서 정한 것](#u1에서-정한-것)에 적는다. grant(D8-5)·삭제 연동(D8-7)·Worker 조립(D8-8)은 없다.

후속(2026-12-24): grant(D8-5, U2)는 [격리 구현](../../../engineering/ANALYSIS_INPUT_GRANT_VERIFICATION.md)했다. 부모 잠금의 차이와 U3에
남긴 발급·교환 조건은 그 기록에 있다. 그 조건(현재 attempt token·send fence)은
[U3](../../../engineering/ANALYSIS_SUBMISSION_VERIFICATION.md)가 더했다. 삭제 연동(D8-7)·Worker 조립(D8-8)은 없다.

후속(2026-12-24): 삭제 연동(D8-7, U4)은 [격리 구현](../../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)했다. Compute의 삭제 operation이 생겨 **보낸 Run도** `ABSENT`를 확인한 뒤
지우는 것으로 D8-7을 고쳤다. Worker 조립(D8-8)은 없다.

## 정리할 문제

[F1](../../../engineering/ANALYSIS_INPUT_VERIFICATION.md)은 두 입력 파일(`ledgerRevisionContent`, `reconciliationManifest`)의 byte와
`analysisInputHash`를 만들 수 있다. 그러나 그 byte를 둘 곳, Compute가 한 번 읽어 갈 권한, 정리 규칙이 없어 Worker가 Compute job을
만들 수 없다. 결정할 것은 다음 여덟 가지다.

| ID | 결정 | 권장안 요약 | 주체 |
|---|---|---|---|
| D8-1 | 파일의 범위(Run별/Revision별)와 저장소 | Revision 단위·내용 주소 파일을 Go 소유 로컬 root에 저장 | Go |
| D8-2 | 형식·암호화·object key·크기 한도 | 파일마다 DEK를 감싼 RIA 계열 암호문, 평문 전체를 메모리에서 검증 | Go |
| D8-3 | Run과의 연결(once-only binding) | Revision 파일 행 + Run별 binding 행. 둘 다 있거나 둘 다 없음 | Go |
| D8-4 | `coreReferenceId` 규칙 | `{revisionId}:{role}:v1`(바이트가 같아야만 같은 ID) | Go |
| D8-5 | grant 발급·교환·갱신 | S1과 같은 단일 사용 token, 분석 전용 table·route·secret | Go |
| D8-6 | 성공·실패·삭제·만료 때의 정리 | 파일은 Revision 삭제 때까지 보존, 미완성 임시 파일은 잠금 기준 sweep | Go |
| D8-7 | 삭제(Run·Session·Book·Account)와의 정합 | 보낸 적 없는 Run의 범위를 Worker 단계까지 넓힘, 보낸 Run은 Compute `ABSENT` 확인 뒤 삭제 | Go, 일부 Context |
| D8-8 | 조립·설정 경계 | 발급은 Worker, 교환은 API process. 분석 전용 flag | Go |

## 확인한 사실

| 사실 | 출처 | 설계에 미치는 영향 |
|---|---|---|
| 두 파일의 byte는 Revision만으로 정해진다. Config·VersionSet·Run은 identity와 `analysisInputHash`에만 들어가고 파일 내용에는 없다. 같은 Revision을 다시 만들면 byte와 hash가 같다 | [F1-A07](../../../engineering/ANALYSIS_INPUT_VERIFICATION.md#결과), [Input Identity](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md) | 같은 Revision의 Run들이 파일을 공유할 수 있다. 다시 만들어도 같으므로 쓰기가 멱등이다 |
| F1 `Build`는 두 `io.Writer`에 쓰면서 size·SHA-256을 센다. 오류 뒤 writer의 byte는 버려야 한다. `coreReferenceId`는 **호출 전에** 받는다 | [`analyticsinput`](../../../internal/modules/analysis/contract/analyticsinput/input.go) | 참조 ID를 hash를 알기 전에 정해야 한다([D8-4](#d8-4-corereferenceid-규칙)) |
| Compute는 `accessUri`를 인증 header 없이 GET한다. host는 `REFINVEST_TRADING_REVIEW_ARTIFACT_HOSTS` 목록에 있어야 하고, redirect·`Content-Encoding`≠identity·다른 `Content-Type`·200이 아닌 응답은 거절한다. 본문은 전부 메모리에 읽고 크기·SHA를 검증한다. 한도는 `REFINVEST_TRADING_ANALYTICS_MAX_INPUT_BYTES`(기본 512 MiB). socket timeout 20초 | [`adapters/analytics/artifacts.py`](https://github.com/refinvest-dev/compute-api/blob/676c608/src/refinvest/adapters/analytics/artifacts.py), [`app/config.py`](https://github.com/refinvest-dev/compute-api/blob/676c608/src/refinvest/app/config.py) | token이 유일한 능력이다. Go API host를 Compute 목록에 더해야 한다. 응답 header를 정확히 맞춘다 |
| Compute는 create·grant 갱신의 `expiresAt`이 자기 시각 기준 `now`보다 뒤이고 `now+5분` 이하일 때만 받는다 | [`analytics_documents.py`](https://github.com/refinvest-dev/compute-api/blob/676c608/src/refinvest/persistence/postgres/analytics_documents.py) | S1과 같이 유효 시간 4분 30초 |
| 입력 한도를 넘는 create는 `503 TEMPORARY_DEPENDENCY_FAILURE`(retryable)이고, 한도 검사가 key 조회보다 앞선다 | [`analytics_jobs.py`](https://github.com/refinvest-dev/compute-api/blob/676c608/src/refinvest/application/analytics_jobs.py) | 재시도로 풀리지 않는 거절이 일시 장애와 같은 응답이다. Go가 먼저 한도를 막아야 한다([D8-2](#d8-2-형식암호화object-key크기)) |
| Context는 grant를 읽기 전용·logical job·Run·role·attempt·deletion generation에 묶고 5분 이내·로그 금지로 정한다. 두 파일은 dispatch 전에 발행하고 기존 `coreReferenceId`의 byte를 바꾸지 않는다 | [Input Identity](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md), [Job Protocol](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md) | 참조 ID와 byte는 일대일이어야 한다 |
| Context Persistence는 필요한 필드가 Revision에 없으면 artifact를 합성하지 않고 `INPUT_SCHEMA_UNSUPPORTED`로 Run을 실패시키라고 한다 | [Persistence](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_PERSISTENCE.md) | 실패 mapping([D9](preparation-deadline-and-leases.md#d9-5-실패-mapping)) |
| Core의 분석 artifact 저장소(`LocalTradingAnalyticsArtifactStore`)는 Revision 디렉터리 아래 `{role}-{sha256}.json`을 AES-GCM(`RIA2`)으로 쓰고 role마다 파일이 하나뿐이다. **이를 부르는 production code는 없다** | [Core `a9a5ff4`](https://github.com/refinvest-dev/core-api/blob/a9a5ff4/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalTradingAnalyticsArtifactStore.kt), [첫 단위 문서](../analysis-first-unit.md#지금-있는-것) | 이어받을 Core 파일이 없다. 이 배치와 이름 규칙만 선례다 |
| Go의 Book·Account 삭제는 이미 Revision 단위 파일 정리(`LegacyRevisionFiles`, 이름 `ledgerRevisionContent-{sha}.json`·`reconciliationManifest-{sha}.json`·`.building-*.tmp`)와 Run별 workspace 잠금·삭제 표식을 갖고 있다 | [Revision·Core spool 검증](../../../engineering/BOOK_DELETION_REVISION_SPOOL_VERIFICATION.md), [`revision_files.go`](../../../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/revision_files.go) | Revision 단위 배치를 고르면 삭제 정리의 상당 부분을 재사용한다. 이름이 다르면 삭제가 막힌다 |
| 정규화 grant S1: 32 byte 난수+HMAC token, 저장은 SHA-256 hex, 단일 사용, 부모 공유 잠금 아래 `INSERT ... SELECT`, redemption은 한 문장의 `UPDATE ... RETURNING`, 모든 실패 404, 소비 뒤 읽기 실패 503, 평문 전체를 메모리에 두고 동시 수를 제한 | [S1 검증](../../../engineering/NORMALIZATION_READ_GRANT_VERIFICATION.md) | [D8-5](#d8-5-grant-발급교환갱신)의 기준선 |
| 지금 Dispatch는 `PENDING` 한 값과 `next_attempt_at`뿐이다. Run은 `preparation_deadline_at`을 접수 때 고정한다. Worker가 만드는 binding·lease·grant column은 없다 | [`0004`](../../../migrations/analysis/0004_run_admission.sql) | 모두 후속 migration 후보다 |

## D8-1 파일의 범위와 저장소

| 안 | 내용 | 장점 | 단점 |
|---|---|---|---|
| **A. Revision 단위·내용 주소 파일, Go 소유 root(권장)** | `{root}/{revisionId}/{role}-{sha256}.json`. role마다 하나. 같은 Revision의 모든 Run이 공유 | 바이트가 Revision만으로 정해지므로 쓰기가 멱등이다. 실패 뒤 새 key의 Run이 다시 만들지 않는다. 삭제는 Revision ID로 처리해 기존 정리 code를 재사용한다 | 파일이 Revision 삭제까지 남는다([D8-6](#d8-6-성공실패삭제만료-정리)). 여러 Run이 공유하므로 Run별 정리로 지울 수 없다 |
| B. Run 단위 파일 | `{root}/{runId}/...`. 암호화 DEK·삭제도 Run 단위 | 수명이 Run과 같아 정리 규칙이 단순하다 | 같은 Revision을 다시 분석할 때마다 수십~수백 MiB를 복제한다. 기존 Revision 정리 code를 쓸 수 없다 |
| C. DB(`bytea`·large object) | | 파일 시스템 의존이 없다 | 한도에 가까운 byte가 Tx·WAL·backup에 들어간다. [AGENTS](../../../AGENTS.md)의 외부 저장 분리와 맞지 않는다 |
| D. 저장하지 않고 redemption 때 F1을 다시 실행 | 준비 단계는 size·SHA만 계산해 pin한다 | 저장·정리가 없다 | 매 fetch가 Record page 읽기 전체를 지고 Compute의 20초 socket timeout 안에서 두 파일을 한 pass로 만들 수 없다(role별 두 pass). DB 지연이 곧 `INPUT_STREAM_ABORTED`다. 보내는 중 원본이 바뀌면 hash가 틀어진다 |

권장은 **A**다. Core의 저장소를 공유하지 않는다. [정규화 인수 결정](../normalization-worker/go-takeover-plan.md#결정과-전제)(저장소·키 공유는 택하지 않음)과
같다. Core는 분석 artifact를 쓴 적이 없으므로 공유할 기존 파일도 없다. 새 root는 Go가 소유하고 Core의 Revision 파일 root와 구분한다.
삭제 정리는 같은 이름 규칙을 쓰는 root를 하나 더 다루도록 넓힌다([D8-7](#d8-7-삭제와의-정합)).

공유가 만드는 한 가지 규칙: **Run별 정리가 Revision 파일을 지우지 않는다.** 파일은 Run이 아니라 Revision의 수명을 따른다.
shared 파일의 reference count 읽기 0만으로 지우는 방식은 쓰지 않는다([저장 설계](../analysis-storage/admission-and-preparation.md#crash자원-채택예산)).

## D8-2 형식·암호화·object key·크기

| 항목 | 권장 | 근거·다른 점 |
|---|---|---|
| 디렉터리와 이름 | `{root}/{revisionId}/{role}-{sha256}.json`, 임시는 `.building-*.tmp`. role은 `ledgerRevisionContent`·`reconciliationManifest` | 기존 삭제 정리의 이름 규칙([`revision_files.go`](../../../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/revision_files.go))과 같다. 경로에 owner·Symbol·filename을 넣지 않는다([Lifecycle](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_DATA_LIFECYCLE.md)의 opaque path 원칙) |
| 암호화 | 파일마다 DEK, DEK를 KEK로 감싸 DB 행에 저장(raw 원본의 `wrap`/`unwrap`과 같은 방식). 암호문은 RIA 계열 header+AES-GCM, AAD에 `{revisionId}:{role}` | Core는 key 하나로 모두 암호화했다. 파일별 DEK는 raw 원본과 같아 key 접근 제거를 정리 단계로 둘 수 있다. 같은 format 이름을 쓸지는 구현 때 정한다 |
| 쓰기 | F1 `Build`의 두 출력을 한도가 있는 메모리에 받고 임시 파일에 암호화해 쓴다. fsync와 bind commit 뒤 최종 이름으로 rename한다([U1에서 정한 것](#u1에서-정한-것)) | commit 전에는 최종 이름이 생기지 않는다. 오류 때는 임시 파일을 지운다(F1의 "오류 뒤 byte는 버린다") |
| 이미 같은 이름이 있을 때 | 새로 만든 byte의 size·SHA가 기존과 같으면 임시 파일을 지우고 기존 파일을 쓴다. role의 다른 hash 파일이 있으면 덮지 않고 identity 충돌로 처리한다 | F1은 결정적이므로 충돌은 F1 변경·변조·source 변동의 신호다. 실패 mapping은 [D9-5](preparation-deadline-and-leases.md#d9-5-실패-mapping) |
| 크기 한도 | Go 설정 `max bytes`(권장 기본 100 MiB, Core의 기본과 같음). Compute의 한도(기본 512 MiB)보다 작거나 같아야 한다. 쓰는 중 한도를 넘으면 중단 | Compute는 한도 초과를 재시도 가능한 503으로 낸다. Go가 create 전에 막아야 한다 |
| 읽기 | S1처럼 평문 전체를 메모리에서 복호화·size·SHA 검증한 뒤 내보낸다. 동시 본문 수를 `MaxConcurrent`로 제한하고 `Close` 때 buffer를 지운다 | 한도×동시 수가 메모리 상한이다. 큰 Revision의 측정 전이므로 streaming(frame별 인증)은 후속 최적화로 두고 지금은 정하지 않는다 |
| 읽기 전 확인 | grant 발급 때 파일 존재·size·header를 확인한다(S1의 "객체 존재 확인"). 전체 SHA는 redemption 읽기에서 확인한다 | 소비 뒤 검증 실패는 grant를 되살리지 않고 503이다. Compute가 새 attempt로 갱신을 요청한다 |

한도 초과 Revision의 Run은 `FAILED`·`ANALYTICS_INPUT_TOO_LARGE`·`retryable=false`다([ADR-105 C3](#context에서-먼저-정할-것)). 한도는 두 입력 파일
**각각의** 평문 byte 수다. 넘으면 잘라서 성공시키거나 한쪽만 보내지 않는다. 수치는 Go 설정이며 Context는 Compute의 한도 이하라는
제약만 둔다.

### U1에서 정한 것

| 항목 | 정한 것 | 이유 |
|---|---|---|
| 쓰기 순서 | 생성 → 임시 파일 → 파일 행·binding commit → rename | DEK가 그 Tx의 행에만 있다. commit 전에 최종 이름을 주면 중단 뒤 열 수 없는 파일이 남는다 |
| 암호화 시점 | F1 출력을 메모리에 모은 뒤 한 번에 암호화 | Go의 AES-GCM은 한 번에 봉인한다. 준비 하나가 두 평문과 암호문 사본을 메모리에 두며 동시 수로 제한한다 |
| 형식 이름 | `RIA3`, 감싼 DEK의 AAD는 `analysis-input:{revisionId}:{role}` | 원본(`RIA1`)·Core 분석(`RIA2`)과 구분한다 |
| identity 충돌 | role의 다른 hash 파일은 `INPUT_CONTENT_HASH_MISMATCH` | 덮지 않는다 |
| 삭제 | bind가 Run `version`을 올려 U4 전까지 삭제가 보류한다 | 지울 수 없는 파일을 가진 Run을 삭제 완료로 만들지 않는다 |

## D8-3 Run과의 연결

저장 후보(이름·column은 후보이며 DDL이 아니다).

| 객체 | 키 | 내용 | 수명 |
|---|---|---|---|
| Revision 파일 행 | `(revision_id, role)` | media type, size, SHA-256, 감싼 DEK·key version, 생성 시각 | Revision |
| Run binding 행 | `run_id` | 두 파일 행 참조, `inputIdentity` JSON(text), `analysisInputHash`, `capabilitySnapshot`, `coreReferenceId` 둘, bind 시각, bind한 claim epoch | Run |

규칙은 [저장 설계의 once-only binding](../analysis-storage/admission-and-preparation.md#worker-준비와-두-artifact의-once-only-binding)을 따른다.

- binding은 **둘 다 없거나 둘 다 있다.** 한 Tx에서 두 파일 행(없으면)과 binding 행을 함께 만든다. 이미 있으면 전체가 같은 tuple일 때만 원 receipt를 돌려주고 다르면 덮지 않는다.
- bind 때 parent-first로 Account·Book·Session 상태, Run이 `PENDING`/`QUEUED`, claim epoch·nonce, Dispatch 위치를 다시 확인한다. F1은 마지막 page 뒤 한 번 확인할 뿐 이후의 삭제를 막지 않는다([F1 한계](../../../engineering/ANALYSIS_INPUT_VERIFICATION.md#남은-것과-한계)).
- 파일 행이 이미 있으면(다른 Run이 먼저 만듦) 새로 계산한 size·SHA가 같아야 한다. 같으면 새 파일을 쓰지 않고 binding만 만든다. 이 경로가 "실패 뒤 새 key로 다시 분석"의 비용을 없앤다.
- create 이후에는 binding을 바꾸지 않는다. grant의 locator·expiry는 binding이 아니다.
- 파일만 만들고 binding이 없는 상태(crash)는 정상이다. 파일 행은 Revision 소유이므로 다음 claim이 같은 byte로 이어받는다. 임시 파일 정리는 [D8-6](#d8-6-성공실패삭제만료-정리).

## D8-4 `coreReferenceId` 규칙

F1은 hash를 알기 전에 ID를 받는다. 권장은 `"{revisionId}:{role}:v1"`(소문자 canonical UUID)다.

- Revision과 role이 byte를 정한다(D8-1). `v1`은 F1 builder의 byte 규칙 세대다. 두 파일 byte를 바꾸는 F1 변경은 접미사를 올린다. Compute 계약은 같은 reference ID에 다른 byte가 오면 `ARTIFACT_IDENTITY_CONFLICT`로 거절한다([Job Protocol](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md)). Compute가 ID를 얼마나 기억하는지는 확인하지 못했으므로, 접미사 없이 byte만 바뀌면 직전 Run의 기록과 충돌할 수 있다고 가정한다.
- Core의 `{revision}:{role}:{sha}`와 달리 hash를 넣지 않는다. 그래야 F1의 현재 API 모양으로 만들 수 있다. 내용 주소는 파일 이름과 binding의 SHA가 가진다.
- ID는 opaque이며 Compute는 해석하지 않는다. 별도 Context 결정이 필요 없다.

## D8-5 grant 발급·교환·갱신

### S1과의 비교

| 항목 | 정규화 원본 grant(S1) | 분석 입력 grant(권장) | 이유 |
|---|---|---|---|
| 대상 | 업로드한 원본 CSV 2개, Session 소유 | F1이 만든 두 파일, Revision 소유 | |
| token·저장 | 32 byte 난수+HMAC, SHA-256 hex만 저장 | 같은 기법. **다른 secret과 도메인 구분 문자열**, 다른 table | 한 token이 다른 route에서 통하지 않게 한다 |
| 단일 사용 | `consumed_at`을 먼저 commit | 같음 | Context의 "unconsumed grant"와 단일 artifact read |
| 유효 시간 | 4분 30초, 원본 만료를 넘지 않음 | 4분 30초. 파일에는 만료가 없다 | Compute의 5분 규칙과 시계 오차 30초 |
| 결속 | dispatch, Session, attempt token, deletion generation, artifact descriptor | **Run, role, attempt token, deletion generation, 파일(revision, role, sha)** | Context의 결속 목록. 분석에는 Session 단위 dispatch가 없다. 분석의 `deletionGeneration`은 Run의 실행 fence다(접수 `0`, 삭제가 Run을 막으면 `1`. Session·Book generation이 아니고 Raw-only 삭제는 올리지 않는다, [ADR-105 C1](#context에서-먼저-정할-것)) |
| 발급 조건 | Account·Book `ACTIVE`, Session `VALIDATING`·삭제 대기 아님, active Run, artifact `ACTIVE`·만료 전 | Account·Book `ACTIVE`, Session `ACCEPTED`·삭제 대기·tombstone 아님(F1 reader와 같음), Run `PENDING`/`RUNNING`, binding 존재, Dispatch가 보낸 의도를 가짐 | **원본만 삭제한 Session은 막지 않는다**([ADR-102](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#접수-조건과-원자성)). S1은 원본 만료·삭제가 막는다 |
| 부모 잠금 | 기록 Tx가 Account → Book → Session `FOR SHARE` 뒤 `INSERT ... SELECT` | 같음 | 삭제 접수가 먼저 잡으면 발급하지 않는다 |
| redemption | 한 문장의 `UPDATE ... RETURNING`이 모든 현재 조건을 다시 확인하고 소비 | 같음. 조건에 Run 상태·attempt token·pinned generation·부모 상태 | 부모 잠금은 잡지 않는다. 삭제 commit 전에 소비한 것은 유효 |
| 실패 응답 | 위조·만료·사용됨·부적격 모두 404, 소비 뒤 읽기 실패 503 | 같음 | Compute는 401·403·404·410을 `INPUT_REFERENCE_EXPIRED`(retryable)로 읽는다 |
| 응답 header | 원본 media type | **`Content-Type`이 파일의 media type과 정확히 같고, `Content-Encoding` 없음 또는 `identity`**, `Content-Length`, `no-store`, redirect 없음 | Compute가 이를 요구한다 |
| route | `GET /internal/trading-review/artifact-grants/{token}` | 별도 route(후보 `/internal/trading-review/analysis-input-grants/{token}`)와 별도 설정 flag | [AGENTS](../../../AGENTS.md)의 "다른 operation의 scope/flag를 상속하지 않는다" |
| 인증 | token만 | 같음. TLS와 Compute host 목록이 보호 | Compute가 header를 보내지 못한다 |
| 발급 주체·교환 주체 | Worker가 발급, API process가 교환 | 같음 | Worker는 listener가 없다 |
| 발급 시점 | create 요청 때와 poll의 grant 갱신 | create 요청과 갱신. 이 단위는 create까지 구현 | 갱신은 poll 단위([AW05](polling-grants-and-retries.md#aw05-grant-action-선택)) |
| grant 갱신 재전송 | 보낼 때마다 새 grant·새 key. **원 key/body 보존은 하지 않았음** | 이 단위에서 정하지 않음. Analytics는 full-body fingerprint(locator·expiry 포함)와 원 key 재사용을 요구한다 | poll 단위의 결정. 이 문서는 grant 행이 갱신 단위의 revision을 담을 수 있게만 한다 |

### 발급 순서

1. Tx 밖: binding의 두 파일을 Stat해 존재·size를 확인한다. 없으면 [자기 치유](#자기-치유)로 간다.
2. token 두 개를 만든다(role마다 하나).
3. 한 Tx: 부모 공유 잠금 → 같은 조건의 `INSERT ... SELECT`로 두 행을 함께 만든다. 하나라도 조건을 잃으면 둘 다 만들지 않는다.
4. commit 뒤 `accessUri`와 `expiresAt`을 만들어 create body에 넣는다. token 원문은 저장하지 않는다.

grant는 D9의 create 의도를 저장하기 **전에** 만들지 않는다. create 의도와 발송 표식을 commit한 뒤 그 의도의 grant를 발급하고 보낸다([D9-3](preparation-deadline-and-leases.md#d9-3-create-제출과-unknown)).

### 자기 치유

저장한 파일이 사라졌거나 size가 다르면, binding이 있는 경우 F1을 다시 실행해 **고정한 size·SHA와 같은** byte를 만든다. 같으면 다시 쓰고 계속한다.
다르면 `INPUT_CONTENT_LENGTH_MISMATCH` 또는 `INPUT_CONTENT_HASH_MISMATCH`로 실패시킨다(재시도 없음, [Job Protocol](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md#safe-failures)의 표와 같은 분류). 원 byte를 되살릴 수 있으면 사용자 실패가 아니다.

### 알려진 비용

Compute worker가 파일을 소비한 뒤 crash하면 같은 attempt를 같은 grant로 다시 시도해 404를 받는다. `INPUT_REFERENCE_EXPIRED`가 retryable로 기록되고 Go가
`START_RETRY_ATTEMPT`를 보내면 attempt 하나가 소모된다(최대 3). 정규화에서도 같은 구조이며 다음 두 가지를 받아들인다.
단일 사용을 풀어 "attempt 안에서는 만료까지 다시 읽기"를 허용하는 안은 Context의 "unconsumed" 표현과 어긋나 택하지 않는다.
실제 빈도는 E2E로 측정한다([AIW-A27](preparation-deadline-and-leases.md#수용-기준-초안)).

## D8-6 성공·실패·삭제·만료 정리

| 자원 | 성공(`COMPLETED`) | 실패(`FAILED`) | 삭제 | 만료·미완 |
|---|---|---|---|---|
| Revision 파일과 파일 행·DEK | 남긴다 | 남긴다(새 key 재분석이 재사용) | Revision을 지울 때 함께([D8-7](#d8-7-삭제와의-정합)). Raw-only 삭제는 지우지 않는다 | 만료 없음. 상한은 Revision 수명 |
| Run binding 행 | Run 보존 중 남긴다 | 같음 | Run과 함께 지운다 | |
| grant 행 | Run과 함께(S1처럼 소비·만료 행도 둔다) | 같음 | Run과 함께 | 4분 30초 뒤 사용할 수 없다 |
| 임시 `.building-*.tmp` | 정상이면 없다 | 같음 | 삭제 표식이 쓰기를 막고 잔여는 정리 | 잠금을 얻을 수 있는 임시 파일만 지운다(파일 나이를 보지 않음, 수신 spool sweep과 같은 규칙) |
| Compute의 입력 사본·job | Compute가 attempt 종료·terminal+PT24H에 지운다 | 같음 | Go의 삭제는 Compute의 `ABSENT`로 확인한다([D8-7](#d8-7-삭제와의-정합)) | |

파일을 Run 종료 때 지우는 안(재사용 포기, 보존 최소화)도 가능하다. 지우려면 "새 Run이 같은 파일을 채택하는 중" 판단을 resource guard로 직렬화해야 한다
([AT-T08](../analysis-decisions.md#at-t08--삭제실제-부재공유-자원)). 이를 후속 최적화로 두고 첫 구현은 Revision 수명으로 한다. 이유는 첫 구현에 새 경합을 더하지 않기 위함이고,
파일은 이미 보관 중인 Revision의 암호화된 파생물이라는 판단이다.

[ADR-105 C4](#context에서-먼저-정할-것)가 이 파일의 분류를 `PSEUDONYMIZED_FINANCIAL`, 보관 **상한**을 Revision 수명으로 정하고
[Data Lifecycle](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_DATA_LIFECYCLE.md)에 행을 더했다.

- 더 일찍 지우는 후속 최적화는 Context 변경 없이 가능하다. 상한을 넘겨 두지 않는다.
- 삭제는 Revision·Session·Book·Account·Member 삭제의 정리와 함께 한다. Raw-only 삭제는 지우지 않는다(ADR-098).
- 만들다 만 임시 파일의 crash orphan은 최대 `PT24H`다. 위의 sweep은 나이를 보지 않으므로 하루 안에 한 번 이상 실행하면 된다. 실행 주기는 Worker 단위가 정한다.
- 파일은 다시 만들 수 있어 backup에 넣지 않는 것이 기본이지만, [자기 치유](#자기-치유)가 **구현·검증되기 전에는 그 기본값을 적용하지 않는다.** 실제 backup 제외는 운영 단계다.
- 일반 조회·AI 전달은 금지한다.

## D8-7 삭제와의 정합

[삭제의 Run 정리](../../../engineering/ANALYSIS_RUN_DELETION_VERIFICATION.md)는 Worker가 Run을 건드리기 전(Run `PENDING`·`QUEUED`·`version=0`,
Dispatch `PENDING`)까지만 닫았다. Worker가 만드는 자원별로 부재를 증명하는 방법은 다음과 같다.

| 자원 | 어디서 | 증명 | Run·Session·Book·Account 삭제 |
|---|---|---|---|
| Run·Dispatch·key·identity 행 | DB | 행 부재 | 기존대로 `PRIMARY_DATA` Tx |
| Run binding·grant 행 | DB | 행 부재 | Run 행보다 먼저 같은 Tx에서 지운다([`runcleanup`](../../../internal/modules/analysis/deletion/internal/adapter/postgres/runcleanup/runcleanup.go) 확장) |
| 새 접수·새 발급·redemption | 부모 상태 | 삭제 접수 commit 뒤에는 발급과 redemption이 조건을 잃어 404 | 부모 잠금과 redemption의 현재 조건 재확인(S1 검증과 같은 시험) |
| Revision 파일·파일 행·DEK | Go root | 파일과 행 부재 | `TEMPORARY_COPIES`의 Revision 파일 정리를 Go 소유 root까지 넓힌다. 이름 규칙이 같아야 한다. writer는 기존 workspace 잠금·삭제 표식 규약을 따른다(삭제 표식 뒤 쓰기는 실패하고 자기 사본을 지운다, [runtime 삭제 계약](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_RUNTIME_DELETION.md#core-component-execution)) |
| Compute job·입력 사본 | Compute | `deleteTradingAnalyticsRuntime`의 `ABSENT`(ADR-105 C2, compute-api#139·#141) | 아래 |

**삭제가 끝날 수 있는 Run의 범위를 넓힌다.** 지금의 "보낸 적 없는 Run"을 "Compute로 create를 보낼 의도를 commit한 적 없는 Run"으로 바꾼다.
D9의 send fence(`create_started_at`)가 비어 있으면 grant도 발급되지 않았고 Compute에는 아무것도 없다. 준비 중이거나 binding까지만 끝난 Run은 이 범위에 든다.

**send fence가 있는 Run은 Compute의 부재를 확인한 뒤 지운다.** 삭제 Worker가 Run ID 기반
[`deleteTradingAnalyticsRuntime`](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_RUNTIME_DELETION.md#analytics-runtime-deletion)을 DB Tx 밖에서
부른다. job ID를 모르는 create UNKNOWN도 같은 Run ID로 처리하고, 늦게 도착하는 create는 Compute의 tombstone이 막는다. `ABSENT` 전에는 Run·Dispatch·binding·grant·파일을
지우지 않는다. Normalization의 runtime 삭제 결과를 Analytics 증거로 재사용하지 않는다. send fence가 없는 Run은 보낸 적이 없다는 Go의 기록이 부재 증거이므로
Compute를 부르지 않는다. 의도는 첫 요청 전에 commit해야 한다. 상태별 규칙은 [D9의 삭제 연동](preparation-deadline-and-leases.md#삭제-연동u4)과
[U4 기록](../../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)에 있다.

**Session 삭제의 Run 집계.** [접수](../../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md)가 저장한 `import_session_id`로 센다. 이 단위는 그 규칙을 바꾸지 않는다. 파일은 Revision ID로 잡으므로
Session 삭제가 지우는 Revision에 대응해 파일을 지운다. Run 행 없는 identity가 남은 Book의 Session 삭제 거절([ARD-A05](../../../engineering/ANALYSIS_RUN_DELETION_VERIFICATION.md#수용-조건과-결과))도 그대로다.

**Raw-only 삭제**는 분석과 입력 파일을 보존한다(Context [Runtime 삭제](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_RUNTIME_DELETION.md#core-component-execution)의 "raw-only는 ledger·evidence·분석 입력을 지우지 않는다"). grant 발급·redemption이 Session의 raw 상태를 보지 않는다.

## D8-8 조립과 설정 경계

- 업무 코드는 `analysis`의 기능 package(후보 `analysis/input` 안의 저장·grant, 또는 새 `analysis/preparation`)에 둔다. ADR-0008의 적용 범위를 넓히는지는 구현 단위에서 판단한다.
  Revision을 읽는 것은 tradingrecord의 공개 contract(`analyticsrevision`)만 쓰고 tradingrecord가 analysis를 import하지 않는 규칙을 유지한다.
- grant redemption은 API process에 덧붙이는 경로다. owner runtime 파일에 분석 전용 flag와 설정(root, key file, secret file, base URL, `maxConcurrent`, `downloadTimeout`)을 둔다. 기본은 꺼짐이며 그것만으로 API가 시작하지 않는다. Worker와 root·key·secret이 같아야 한다.
- token 기법(난수+HMAC+hash 저장)은 현재 `tradingrecord/normalization/internal`에 있다. 분석이 쓰려면 platform의 기술 package로 옮기거나 복사해야 하며 둘 다 업무 정책은 포함하지 않는다. 동작을 바꾸지 않는 이전을 구현 단위의 첫 변경으로 권장한다([F1의 canonical JSON 이전](../../../engineering/ANALYSIS_INPUT_VERIFICATION.md#구현)과 같은 방식).
- Book·Account·ImportSession 삭제 Worker도 같은 Go 입력 root를 설정해야 한다(`{prefix}ANALYSIS_INPUT_ROOT`).
- Compute 쪽 선행: Go API host를 `REFINVEST_TRADING_REVIEW_ARTIFACT_HOSTS`에 추가하고 TLS 신뢰를 맞춘다. 분석 Worker가 같은 목록을 쓴다.
- token·URL·object path·DEK는 log·trace·metric label에 넣지 않는다. 오류는 값을 숨긴 stage 이름만 남긴다.

## Context에서 먼저 정할 것

[ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md)가 답했다. 제목과 ID는 링크를 유지하려고 남긴다.

| ID | 질문 | 결정 | 남은 것 |
|---|---|---|---|
| C1 | create body의 `deletionGeneration`은 Session과 Book의 generation 중 무엇인가([접수 기록](../../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md#정책에-확인할-것)) | 둘 다 아니다. **Run의 실행 fence**다. 접수한 Run은 `0`, Run을 막는 삭제(Session·Book·Account·Member)가 접수되면 `1`. Raw-only 삭제는 올리지 않는다. 값을 접수 때 고정해 UNKNOWN 재전송·grant 갱신에 같은 값을 보낸다. `analysisInputHash`·logical key에는 넣지 않고 create fingerprint에는 들어간다 | 새 저장 counter는 필요 없다(차단 여부에서 파생). 접수가 저장한 Session·Book generation 두 값은 이 결정에 필요하지 않다 |
| C2 | Analytics 실행 자원의 실제 부재와 create fence를 제공하는 계약이 있는가 | 없었다. Run ID 기반 `deleteTradingAnalyticsRuntime`을 추가한다(wire만 채택) | 실제 Compute와의 수용(Compute 구현과 Go 삭제 Worker의 호출은 격리 확인) |
| C3 | 입력이 한도를 넘는 Revision의 공개 실패 code | 새 code `ANALYTICS_INPUT_TOO_LARGE`, Run `FAILED`, `retryable=false`. 접수 거절(`422`)로 쓰지 않는다 | Go의 공개 실패 code 목록에 반영은 실패를 저장하는 단위에서. code 이름은 Context가 검토를 요청해 둔 상태 |
| C4 | 분석 입력 파일의 보존 등급과 기간 | `PSEUDONYMIZED_FINANCIAL`, 보관 상한은 Revision 수명([D8-6](#d8-6-성공실패삭제만료-정리)) | backup 제외는 자기 치유 검증 뒤 |
| C5 | Revision 원본 hash 재계산이 틀린 경우(F1 `ErrIntegrity`)의 공개 code | hash·count 불일치는 `INTERNAL_ERROR`, manifest·evidence 참조 오류는 `EVIDENCE_REFERENCE_INVALID`. 둘 다 `retryable=false`([D9-5](preparation-deadline-and-leases.md#d9-5-실패-mapping)) | 운영 구분은 로그·metric의 stage 이름 |

C6(기한 뒤 UNKNOWN 재전송의 성공)은 [D9](preparation-deadline-and-leases.md#context에서-먼저-정할-것)에 적는다.

Go 내부 질문(Context 불필요): 파일 형식 이름(RIA 계열을 재사용하는지), 감싼 DEK의 table 위치, token 기법의 이전 방식, Go 소유 root를 기존 workspace 규약에 어떻게 올리는지.
수용 기준 초안과 구현 단위는 [D9 문서의 끝](preparation-deadline-and-leases.md#구현-후속-단위)에 있다.
