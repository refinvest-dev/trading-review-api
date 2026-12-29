# ValidateImportSession 접수 설계

상태: **설계**(2026-12-17). 구현 순서 1의 순수 계산(`domain/normalization`)은 [구현·검증](../../engineering/IMPORT_VALIDATE_NORMALIZATION_DOMAIN_VERIFICATION.md)했다.
구현 순서 2의 Use Case·접수 Store·조립은 [구현·검증](../../engineering/IMPORT_VALIDATE_ADMISSION_VERIFICATION.md)했다(CI 통과(Linux, `-race`, 필수 PostgreSQL)).
내부 HTTP·위임·명시 Main 선택(기본 off)은 [구현·검증](../../engineering/IMPORT_VALIDATE_HTTP_VERIFICATION.md)했다(CI 통과(Linux, `-race`, 필수 PostgreSQL)).
아래 SQL 표현은 PostgreSQL에서 실행해 확인하지 않았다.

제품 정책 정본은 [ADR-099 검증 접수 위임과 재호출 정책](https://github.com/refinvest-dev/context/blob/3bb3665/docs/TRADING_REVIEW_IMPORT_VALIDATE_POLICY.md)이다.
이 문서는 Go에서의 책임 배치·Tx·저장 형식만 정한다. 응답·오류·버전 선택 규칙은 정본을 따르고 여기서 바꾸지 않는다.

## 범위

| 구분 | 항목 |
|---|---|
| 포함 | 접수 Use Case, Tx Store, Run·Attempt·Dispatch 저장 형식, 이후 내부 HTTP·Main 선택의 경계 |
| 제외 | Retry([별도 구현](../../engineering/IMPORT_RETRY_ADMISSION_VERIFICATION.md)), Normalization Worker·grant·polling, 결과 발행, Core 중계, Writer 전환, Run DDL |

접수만 켜면 Session이 `VALIDATING`에 머문다. Worker와 결과 발행이 준비되기 전에는 route를 활성화하지 않는다.
Raw 조회·업로드의 선택 설정은 Validate를 켜지 않으며 Validate는 자체 scope와 선택 설정을 쓴다.

## Command와 Result

| 입력 | 내용 |
|---|---|
| OwnerID, MemberRevision | 검증한 위임과 authority 결과. 요청 body에서 받지 않는다. |
| SessionID, Key | path, `Idempotency-Key` |
| Target | 없음(`{}`·`null`) 또는 요청 `targetVersionSet` object의 canonical JSON |

adapter는 body가 object이고 `targetVersionSet` 외 field·중복 key가 없는지 확인한 뒤 canonical 문자열만 넘긴다.
raw JSON·HTTP DTO는 Domain에 전달하지 않는다. Result는 접수 Tx 안에서 읽은 현재 `TradingImportSession` view다.
commit 뒤의 두 번째 조회를 만들지 않아 "접수됐지만 조회 실패"인 경로를 없앤다. 현재 조회 projection은 pool
reader이므로 Tx binding을 분리해 재사용한다.

## 처리 순서

### Tx 밖

1. 위임을 검증한다. `scope=trading-review:import:validate`, caller operation `validateOwnerTradingImportSession`,
   profile은 ADR-091을 따른다.
2. Core authority를 확인하고 Member 승인 revision을 받는다.
3. body·key 형식을 검증하고 canonical target을 만든다.
4. `runID`, `dispatchID`, `attemptToken`(UUID v4)을 만든다. replay로 끝나면 버린다.

RetryPolicy와 결과 전달 정책은 startup에서 검증한 불변 설정 값이다. 요청마다 외부 I/O를 하지 않는다.

### 접수 Tx

READ COMMITTED 단일 Tx이며 [ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 Tx-bound capability로 참여한다.

| 순서 | 동작 | 실패 |
|---|---|---|
| 1 | 전환 gate: advisory shared lock 뒤 `trading_normalization_transition.paused` 확인 | 503 `TRADING_REVIEW_UNAVAILABLE` |
| 2 | Member 현재 행 공유 잠금과 revision 확인 | 403 `MEMBER_ACCESS_DENIED` / 503 `AUTHORITY_UNAVAILABLE` |
| 3 | owner 조건으로 Session의 Book을 찾는다(잠금 없음, 힌트) | 부재 404, tombstone 410 |
| 4 | Account control → Account → Book → Session `FOR UPDATE`, tombstone·`deletion_pending`·관계 확인 | 404 / 410 `RESOURCE_DELETED` |
| 5 | key claim(`trading_idempotency`, operation `validateTradingImportSession`) | 다른 fingerprint 409 |
| 6 | 기존 claim이면 현재 view를 반환하고 끝낸다 | — |
| 7 | 명시 target과 Session pin의 canonical 비교 | 422 `VERSION_UNAVAILABLE` |
| 8 | 상태 분기(아래) | 409 `RESOURCE_STATE_CONFLICT` |
| 9 | 저장 pin·terms 로드와 catalog exact 지원 확인 | 422 `VERSION_UNAVAILABLE` |
| 10 | Artifact를 ID 순으로 잠그고 role·retention·만료·dialect 확인 | 아래 표 |
| 11 | Run·Attempt·Dispatch·audit Insert, Session 조건부 Update | 409 `CONCURRENT_MODIFICATION` |
| 12 | key mapping 완료, 현재 view를 읽고 commit | commit 미확정 503 |

4까지의 잠금 순서는 현재 Go의 Create·Upload·Raw-only 삭제와 같은 Account control → Account → Book → Session이다.
1·2는 부모 잠금보다 먼저 잡는다. 5 이후의 실패는 claim을 포함해 전부 rollback하므로 접수 실패는 mapping을
남기지 않는다. 같은 Session의 동시 요청은 4에서 직렬화되고, 서로 다른 Session에 같은 key를 쓰면 5의 unique
index에서 하나로 수렴한다.

1의 전환 gate는 Core의 기존 운영 정지 장치(V10)다. ADR-099가 언급하지 않지만, 공용 DB에서 Go 접수가 이를
무시하면 정지 중에도 새 dispatch가 생긴다. Go는 그대로 따르는 것으로 설계한다. Core와 같이 replay에도 적용하므로
pause 중에는 원 접수의 복구도 503이며 client는 같은 key로 다시 보낸다.

6에서 저장 mapping의 `resource_id`가 없거나 요청 Session과 다르면 무결성 오류(500)로 끝내고 신규 접수로 바꾸지
않는다.

### 상태 분기

| Session 상태 | 처리 |
|---|---|
| `RECEIVED` | 9 이후의 신규 접수 |
| `VALIDATING` | 같은 owner·Session·Book의 active 상태 Run ID가 `active_normalization_run_id`와 같으면 mapping을 완료하고 view 반환. 아니면 409 |
| `ACCEPTED`·`REJECTED`·`PROCESSING_FAILED` | 409 |

active 상태는 `DISPATCH_PENDING`, `SUBMITTED`, `RUNNING`, `RESULT_READY`, `PUBLISHING`, `RETRY_WAIT`다.

### Artifact 확인

| 조건 | 결과 |
|---|---|
| 역할의 row 없음 | 422 `MISSING_REQUIRED_ARTIFACT` |
| 역할당 둘 이상 | 409 `ARTIFACT_ROLE_CONFLICT` |
| retention이 `ACTIVE` 아님 | 410 `SOURCE_ARTIFACT_DELETED` |
| 관측 시각 ≥ `raw_expires_at` | 410 `SOURCE_ARTIFACT_EXPIRED` |
| dialect가 `AUTO`도 역할 값도 아님 | 400 `REQUEST_INVALID` (Core 동작 유지) |
| 저장된 size·hash·descriptor 이상 | 500 `INTERNAL_ERROR`(Restore 이상) |

`TRADE_HISTORY`, `POSITION_HISTORY` 순으로 판정한다. 마지막 줄은 Core가 410으로 돌려주던 경우지만 Go는 저장
이상을 만료로 바꾸지 않는다. 만료 판정과 `created_at`은 모든 잠금 뒤에 한 번 읽은 주입 clock을 쓴다. 그 시각이
`session.updated_at`보다 이르면 저장하지 않고 503으로 끝낸다.

Session과 Book의 position mode가 다르거나 timezone이 비어 있으면 Core와 같이 `REQUEST_INVALID`다.

### 저장 pin

Create가 저장한 `trading_import_pin_origins`와 archive 3종(manifest·승인 evidence·terms)을 기존 byte 검증으로 다시
읽는다. current 설정과 `ResolvePins`는 쓰지 않는다.

- pin 또는 승인 snapshot이 없는 Session은 422 `VERSION_UNAVAILABLE`이다. current로 채우지 않는다.
- "실행 가능"은 로드한 catalog에 원 profile·manifest·VersionSet의 exact 조합이 있는지다. `Provider`에는 현재
  policy→profile 해석만 있으므로 저장 pin의 지원 여부를 답하는 method가 필요하다.
- 지원하지 않는 profile은 422, archive byte·digest 불일치는 500이다.
- replay(6)는 pin을 읽지 않는다. catalog에서 내려간 버전이 원 접수의 복구를 막지 않는다.

Validate를 선택하면 Create를 선택하지 않아도 pin catalog를 startup에서 로드해야 한다.

## 저장 형식

Go migration에는 Run·Attempt·Dispatch DDL이 없다. 공용 DB의 Core schema
([V3](https://github.com/refinvest-dev/core-api/blob/93a3ee7/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·V4·V6·V9·V10)를
정본으로 쓰고 column·JSON 형식은
[Core 접수 adapter](https://github.com/refinvest-dev/core-api/blob/93a3ee7/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAdmissionRows.kt)의
insert와 맞춘다. 테스트는 같은 column·제약·partial unique index를 가진 fixture를 쓴다.

### Run 초기값

| column | 값 |
|---|---|
| `id` / `retry_of_run_id` | `runID` / NULL |
| `input_fingerprint` | `inputSetHash` V1 |
| `logical_key` | owner·`inputSetHash`·`deletionGeneration`·결과 pair의 canonical hash |
| `input_json` | 아래 |
| `input_identity_json` | [V1 9개 field](importing-domain/normalization-run.md)의 canonical JSON |
| `target_version_set_json` | Session의 `version_set_json` 원문 |
| `instrument_terms_json` | terms snapshot의 `instruments` 배열 canonical JSON |
| `data_policy_version` | Session pin |
| `retry_policy_version`·`retry_policy_json` | `policyVersion`, `maxAttempts`, `maxElapsedTime`, `initialDelay`, `maxDelay`, `jitter` |
| `result_delivery_policy_json` | `RESULT_DELIVERY_V1`, `SINGLE_RESOURCE`, `maxAcceptedPayloadBytes`, `["identity"]` |
| `deletion_generation` | 잠근 Session의 값 |
| `status`·`current_attempt`·`version` | `DISPATCH_PENDING`, 1, 0 |
| `attempt_token`·`next_attempt_at` | `attemptToken`, `created_at` |
| `started_at`·`completed_at`·`compute_job_id`·`last_failure_code` | NULL |
| 결과 pair | `TRADING_NORMALIZATION_RESULT_V1` / `TRADING_NORMALIZATION_RESULT_HASH_V1` |

기간은 Core가 `Duration.parse`로 읽는 ISO-8601 문자열(`PT1H`)로 쓴다.

`input_json`은 `artifacts`, `venue`, `productFamily`, `positionMode`, `settlementAsset`, `sourceTimezone`,
`reviewTimezone`이다. `artifacts`는 role 순이고 `artifactId`(**JSON number**), `role`, `sha256`, `contentLength`,
`mediaType`, `dialect`를 가진다. 현재 Go의 Raw-only 삭제가 `artifactId`를 정수로 읽어 영향받는 Run을 고르므로
문자열로 쓰면 해당 Run이 "판별 불가"가 된다. `input_identity_json`의 ID는 반대로 문자열이다.

### Attempt·Dispatch·Session·audit

- Attempt: `(runID, 1, attemptToken, started_at=created_at)`.
- Dispatch: `dispatchID`, `runID`, `compute_key`, `PENDING`, `attempt_count=0`, `next_attempt_at=created_at`, lease NULL,
  Run과 같은 결과 pair. `create_started_at`은 NULL이며 Worker가 제출 직전에 쓴다.
- Session: `VALIDATING`, `active_normalization_run_id`, `validation_started_at`, `updated_at`, failure 4개 column NULL,
  `version+1`. 조건은 owner·`version`·`deletion_generation`·`status='RECEIVED'`·`NOT deletion_pending`이며 1건이 아니면
  `CONCURRENT_MODIFICATION`이다.
- audit: `trading_normalization_audit`에 `VALIDATION_ADMITTED`.

### 식별자와 hash

`runID`·`dispatchID`·`attemptToken`은 **UUID를 유지한다**. column이 UUID이고 Snowflake 규칙을 적용하려면 공용 schema와
Worker·삭제 writer를 함께 바꿔야 한다. 기존 ID·hash 계약 보존([ADR-0006](../adr/0006-explicit-snowflake-state-provisioning.md))의
범위로 본다.

| 값 | 정의 |
|---|---|
| public fingerprint | (UTF-8 byte 길이 + `:` + 값) 연결의 SHA-256. parts는 SessionID, canonical target 또는 빈 문자열, `validate`. 기존 `framedFingerprint`는 NUL 구분(A)이라 쓰지 않고 `:` 구분(B)을 둔다 |
| `inputSetHash` | `input_identity_json`의 RFC 8785 subset SHA-256 |
| `logical_key` | `ownerScope`, `inputSetHash`, `deletionGeneration`, `resultSchemaVersion`, `resultHashSpecificationVersion` |
| `compute_key` | `operationKind=NORMALIZATION`, `coreLogicalAggregateId=runID`, `logicalRequestKey=logical_key`, `initialAttemptToken`, `targetVersionSetHash`, `deletionGeneration` |

canonical JSON은 key를 UTF-16 순으로 정렬한다. Go `encoding/json` 기본 출력은 `<`·`>`·`&`·U+2028·U+2029를 다르게
escape하므로 그대로 쓰지 않는다. context fixture의 vector는 `inputSetHash`를 담고 있고 나머지 세 값의 vector는
확인하지 못했다. 구현 전에 Core 산출값으로 고정 vector를 만든다. public fingerprint는 인계 전 Core가 남긴 key를
Go가 replay할 수 있어야 하므로 byte까지 같아야 한다.

### grant 갱신 기한

ADR-099는 "ADR-064의 grant 갱신 기한을 Run에 고정한다"고 적지만 Core schema에는 column이 없고, Compute 생성
요청에도 field가 없다. Core는 `run.created_at + maxElapsedTime`(Run에 고정한 RetryPolicy)을 Run 예산으로 쓰고,
`grantRenewalCutoffAt`은 Compute Job이 자체로 고정한다. Go도 새 column 없이 `created_at`과 `retry_policy_json`으로
고정하는 것으로 설계한다. 이 해석으로 정본 문장이 충족되는지는 **context 확인이 필요하다**. 새 column이나 wire
field를 Go에서 만들지 않는다.

## 패키지 배치

| 위치(`internal/modules/tradingrecord` 기준) | 책임 |
|---|---|
| `contract/importvalidate` | Command·Result·오류 |
| `internal/domain/normalizationrun` | identity·canonical hash·key·Run 초기 상태. SQL·HTTP 없음 |
| `importing/internal/application` | 처리 순서. `withTx` 경계, replay·상태·Artifact 판정 |
| `importing/internal/port` | 접수용 Store |
| `importing/internal/adapter/postgres` | 잠금·claim·Insert·조건부 Update, Member 잠금 |
| `importing` | 공개 조립. Runner 조립, `ErrCommitUnknown` → 접수 결과 미확정 |

Store는 기존 Create·Upload Store를 넓히지 않고 접수 전용으로 둔다. 오류는 정본의 공개 code마다 구분하는 contract
오류로 두고 HTTP status 변환은 inbound adapter가 한다. 내부 HTTP·위임 decoder·bootstrap은 Upload와 같은 위치에
별도 파일로 둔다.

commit 결과를 모르면 `VALIDATE_IMPORT_SESSION_OUTCOME_UNKNOWN`만 반환한다. 서버의 사후 probe는 두지 않는다.
같은 key의 재호출은 claim의 unique index와 부모 잠금 때문에 원 Tx의 결과에 수렴한다.

## 구현 전에 필요한 것

| 항목 | 상태 |
|---|---|
| Validate용 Member 공유 잠금 함수(Auth 소유, Upload의 `lock_trading_import_upload_member`에 대응) | 없음. 테스트는 fixture |
| `logical_key`·`compute_key`·public fingerprint 고정 vector | 완료. Core의 컴파일된 계산기를 실행한 출력으로 고정했다 |
| grant 갱신 기한 해석의 context 확인 | 미확인 |
| RetryPolicy·전달 정책의 배포 설정 key와 값 | Go 쪽 임시 key(`importValidateSettings`)로 구현했다. context 확정 전 |
| 저장 pin의 catalog 지원 확인 method | 완료. `Provider.Supports`. root 옵션과의 연결은 순서 3 |

## 구현 순서

1. `domain/normalization`: identity·hash·key와 고정 vector. **구현·검증 완료**.
2. 접수 Use Case·Store, PostgreSQL 통합 테스트. **구현 완료, PostgreSQL 통합 테스트 CI 통과**.
3. 내부 HTTP·위임·명시 Main 선택. 기본 off. **구현 완료, PostgreSQL HTTP 통합 테스트 CI 통과**.

## 수용 기준

[정본의 구현 수용 표](https://github.com/refinvest-dev/context/blob/3bb3665/docs/TRADING_REVIEW_IMPORT_VALIDATE_POLICY.md)에
Go에서 다음을 더한다. 상태는 항목별로 적는다. Core의 실제 migration으로 만든 DB에서는 어느 것도 확인하지 않았다.

- Go가 접수한 Run을 Raw-only 삭제가 `affected`로 판별해 `OBSOLETE`로 바꾼다. 두 commit 순서 모두. [테스트](../../engineering/IMPORT_VALIDATE_ADMISSION_VERIFICATION.md#raw-only-삭제와의-commit-순서)가 CI에서 통과했다.
- 저장한 row를 Core의 Run 복원 규칙(identity 일치·`Duration.parse`)이 읽을 수 있다. **미확인**.
- 전환 gate가 paused면 Run·Dispatch·mapping 없이 503이다. replay 포함 CI 통과.
- catalog에서 뺀 pin의 replay는 성공하고 신규 key는 422다. 단위 테스트(fake Store)만 통과했고 PostgreSQL에서는 확인하지 않았다.
