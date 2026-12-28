# ValidateImportSession 채택 요청안

상태: **Context가 ADR-099로 채택했다.** 이 문서는 채택 전 요청 기록이며 아래의 '제안'·'미채택' 서술은 작성 당시
(context afa7b01, 이 저장소 9a21687) 기준이다. 현재 기준은
[채택 정책](https://github.com/refinvest-dev/context/blob/3bb3665/docs/TRADING_REVIEW_IMPORT_VALIDATE_POLICY.md)과
[Go 접수 설계](../docs/design/import-validate-admission.md)다.

## 요청 배경

Go는 Import 생성·업로드·조회까지 격리 구현했지만 `POST /trading-import-sessions/{importSessionId}/validation`은
ADR-076(DRAFT)에 남아 있어 정규화를 접수할 수 없다. Session이 `RECEIVED`에서 더 진행하지 못하므로 이후의
Ledger·Analysis도 Go에서 이어지지 않는다.

[ADR-085](https://github.com/refinvest-dev/context/blob/main/docs/DECISIONS.md)는 Validate·Retry의 나머지 후보와
ADR-076 전체를 채택하지 않는다고 명시한다. 이 문서는 **Validate 한 operation**의 채택을 요청한다.

## 요청 범위

| 구분 | 항목 |
|---|---|
| 요청 | Validate의 접수 조건·버전 선택·fingerprint/재호출·응답/오류·내부 위임·Member 차단 순서 |
| 제외 | Retry, quality report, ImportSession 삭제, filename 필수성(IC-P01), 보조 필드(IC-P04) |
| 채택해도 열리지 않는 것 | 운영 활성화, Core 중계, Normalization Worker·결과 발행, 데이터 인계 |

Retry를 함께 요청하지 않는 이유는 별도 410 shape와 새 Run의 실행 정책 선택이 필요하기 때문이다. 다만 Retry 없이는
`PROCESSING_FAILED` Session을 Go에서 다시 실행할 수 없으므로 **Writer 전환 전에는 Retry도 채택·구현돼야 한다**.

## 이미 정해져 다시 묻지 않는 것

| 기준 | 내용 |
|---|---|
| ADR-064 | 생성 멱등 접수, grant 갱신·attempt 재시도 |
| ADR-065 | 입력 identity(`inputSetHash`), single-read grant, 상태 구분, RetryPolicy의 admission pin, 발행 Tx |
| ADR-066·067 | 결과 무결성, 결과 전달 정책의 admission pin |
| ADR-084·085 | Create 시점의 VersionSet·초기 Normalizer/Reconstruction·terms 고정 |
| ADR-072 | Core 중계, Go 단일 쓰기 |

public fingerprint·Compute create key·attempt token·hash 입력은 바꾸지 않는 것을 전제로 한다.

## Context 결정 요청

각 항목의 "제안"은 채택 전까지 구현 기준이 아니다.

### V-01. 버전 선택 시점

공개 OpenAPI는 `targetVersionSet`을 생략하면 "server-selected current exact set을 admission에서 pin"한다고 적는다.
반면 ADR-084·085는 Create 시점에 버전을 고정하며, 관측된 Core source도 Session의 pin과 다른 요청값을 거절한다.

| 입력 | 제안 |
|---|---|
| `{}` 또는 `targetVersionSet: null` | Session의 원래 pin을 사용한다. current를 새로 선택·저장하지 않는다. |
| 명시한 값이 Session pin과 canonical exact 일치 | 접수한다. |
| 명시한 값이 다름 | 422 `VERSION_UNAVAILABLE`. |
| Session pin을 현재 배포가 실행할 수 없음 | 422 `VERSION_UNAVAILABLE`. 가까운 버전으로 대체하지 않는다. |

- **대안:** Validate 접수 때 처음 고정한다. Create 응답의 `versions` 의미, ADR-084·085의 pin, 기존 Session을 함께
  바꿔야 하므로 권하지 않는다.
- **함께 정할 것:** "실행 가능"의 기준이 승인 catalog 포함인지 current 전체와의 일치인지. 제안은 승인 catalog 포함이다.
- **함께 정할 것:** pin이 없는 legacy Session의 신규 접수 오류. current로 채워 실행하지 않는다는 것이 전제다.
- **계약 영향:** 공개 OpenAPI의 `targetVersionSet` 설명을 고쳐야 한다.

### V-02. fingerprint와 재호출

| 항목 | 제안 |
|---|---|
| namespace | owner + `validateTradingImportSession` + `Idempotency-Key` |
| fingerprint | 기존 B profile 보존(byte 길이 + `:` + 값): Session ID, 요청 target의 canonical JSON 또는 빈 문자열, `validate` |
| 생략/`null`과 명시한 같은 pin | 실행 입력은 같아도 fingerprint는 다르다. 같은 key로 섞어 쓰면 409. |
| 같은 key 재호출 | Session이 terminal이어도 원 접수의 현재 Session. 새 Run/Dispatch 없음. |
| 확인 순서 | 인증·owner → 현재 접근 Guard → key mapping → 새 접수일 때만 상태·raw TTL·버전 검사 |
| `VALIDATING`에 다른 key | active Run이 일치하면 현재 Session을 반환하고 새 key mapping을 같은 Session에 기록한다. |
| terminal Session에 다른 key | 새 Run을 만들지 않고 409. `REJECTED`를 수정 입력으로 되돌리지 않는다. |

마지막 두 줄은 source 동작을 다시 확인해야 한다. 기존 저장 mapping으로 판별할 수 없는 legacy row는 새 접수로
간주하지 않는다.

### V-03. 접수 조건·상태·오류

접수 조건은 모두 최종 Tx에서 다시 확인한다.

- 요청 owner의 Session이고 Account → Book → Session의 현재 Guard와 deletion generation이 유효하다.
- Session이 `RECEIVED`다.
- 역할별 Artifact가 정확히 하나씩 둘 다 `UPLOADED`이고 raw가 `ACTIVE`이며 만료 전이다. 만료 시각과 같으면 만료다.
- V-01의 버전 조건을 만족한다.

| 상황 | 제안 |
|---|---|
| 필수 role 누락 | 422 `MISSING_REQUIRED_ARTIFACT`. Session과 slot 유지. |
| raw 만료 | 410 `SOURCE_ARTIFACT_EXPIRED` |
| 삭제된 Session·상위 | 410 `RESOURCE_DELETED` |
| 버전 불가 | 422 `VERSION_UNAVAILABLE` |
| 상태·identity·멱등 충돌 | 기존 409 code |
| 접수 전 의존성·전환 gate 실패 | 503. Run/Dispatch/mapping을 남기지 않는다. |

접수 뒤의 결정적 source 오류는 `REJECTED`, 운영·무결성 실패는 `PROCESSING_FAILED`다(ADR-065). 새 공개 code는
요청하지 않는다. 현재 공개 OpenAPI에 없는 500 선언 추가는 IC-P05의 권장을 따른다.

### V-04. 응답 시점

202와 현재 허용되는 전체 `TradingImportSession`을 반환한다. Worker가 빨랐다면 이미 terminal일 수 있으며
응답이 반드시 `VALIDATING`이라는 조건은 두지 않는다. commit 뒤 조회 실패·응답 유실은 미접수를 뜻하지 않고
같은 key로 복구한다(IC-P05). `VALIDATING`을 단정하는 integration harness는 함께 고쳐야 한다.

### V-05. 내부 HTTP와 위임

| 항목 | 제안 |
|---|---|
| route | `POST /internal/trading-review/v1/import-sessions/{sessionId}/validation` |
| audience | `refinvest:trading-review:import:v1` |
| scope | `trading-review:import:validate` |
| caller | 내부 `validateOwnerTradingImportSession`을 명시 allowlist, 기본 거부 |
| 위임·TTL·크기 | ADR-091의 위임 profile |
| Member Authority | 같은 operation·scope를 지원 범위에 추가 |

내부 OpenAPI 초안은 Validate와 Retry가 `trading-review:import:admit` 하나를 공유한다. Go는 operation별 전용 scope를
원칙으로 하므로 분리를 제안한다. 공유를 유지하려면 그 결정을 채택문에 명시해 달라.

### V-06. Member 차단과 접수 commit의 순서

제안은 ADR-095와 같은 방식이다. 접수 Tx가 같은 PostgreSQL primary의 Member 현재 행을 공유 잠금으로 읽고 쓰기
허용·승인 revision을 확인한다. 차단이 먼저면 403 `MEMBER_ACCESS_DENIED`, 확인 불가나 revision 변경은 503
`AUTHORITY_UNAVAILABLE`이다. 권위 RPC는 Tx 밖에서 실행한다.

### V-07. 접수 때 고정하는 실행 정책

ADR-065·067의 RetryPolicy와 결과 전달 정책, ADR-064의 grant 갱신 기한을 Go가 접수 때 고정한다. 의미는 바꾸지
않는다. 전환 전후 값을 누가 공급하고 Core와 같게 유지하는지 정해 달라.

## Go 저장소에서 정할 것

Context 결정과 별개로 이 저장소에서 확정한다.

| 항목 | 내용 | 제안 |
|---|---|---|
| 신규 Run/Attempt/Dispatch ID | 기존 열은 UUID인데 Go 규칙은 신규 Aggregate ID를 Snowflake로 둔다. 기존 ID 보존은 정해졌지만 신규 Run의 형식은 명시되지 않았다. | UUID 유지. 공용 스키마 변경을 피한다. |
| Run 테이블의 정본 | 이 저장소의 migration에는 Run/Attempt/Dispatch DDL이 없고 삭제 테스트의 투영만 있다. | Core 스키마를 기준으로 writer 투영을 대조한다. |
| 잠금 순서 | ADR-095는 등록·삭제·Validation·후보 복구의 잠금 순서를 함께 대조하도록 요구한다. | 구현 전에 기존 writer와 대조한다. |
| 삭제와의 경합 | Raw-only 삭제는 `VALIDATING` Session을 `PROCESSING_FAILED`로 바꾸고, Book·Account 삭제는 Run을 정리한다. | 접수와 두 삭제의 commit 순서를 수용 시험에 넣는다. |

## 채택 뒤 구현 순서와 gate

1. Context 채택과 OpenAPI·authority profile 반영.
2. 접수 Use Case와 Tx Store의 격리 구현: Run·Attempt·Dispatch·Session `VALIDATING`·mapping의 원자 저장.
3. 내부 HTTP와 명시 Main 선택.
4. Normalization Worker: 제출·grant·polling·결과 검증.
5. 결과 발행. Ledger 계약(ADR-077/LP)이 미채택이므로 발행 전에 별도 채택이 필요하다.
6. Retry 채택·구현, Core 중계, 서비스 E2E, 운영 인계.

**2~3만으로 활성화하면 Session이 `VALIDATING`에 머문다.** 4~5가 준비되기 전에는 실제 요청을 받지 않는다.

## 수용 기준

- role 누락, raw 만료 경계(직전·같음·직후), generation 변경.
- 같은 key·다른 key의 동시 Validate에서 Run/Dispatch가 하나다.
- 생략·`null`·명시 pin·다른 버전과 current 교체.
- Member 차단·삭제 접수와의 양방향 commit 순서.
- 중간 DB 실패의 전체 rollback, commit 응답 유실 뒤 같은 key 복구.
- 접수 실패가 Run·Dispatch·mapping·Revision을 남기지 않는다.

모두 **미실행**이다.

## 근거와 확인하지 못한 것

- context: [ADR 목록](https://github.com/refinvest-dev/context/blob/main/docs/DECISIONS.md),
  [계약 후보](https://github.com/refinvest-dev/context/blob/main/docs/trading-review/import/drafts/TRADING_REVIEW_IMPORT_CONTRACT_DRAFT.md),
  [재호출 후보](https://github.com/refinvest-dev/context/blob/main/docs/trading-review/import/drafts/TRADING_REVIEW_IMPORT_REPLAY_DRAFT.md),
  [응답 후보](https://github.com/refinvest-dev/context/blob/main/docs/trading-review/import/drafts/TRADING_REVIEW_IMPORT_RESPONSE_DRAFT.md),
  [내부 HTTP 초안](https://github.com/refinvest-dev/context/blob/main/docs/trading-review/import/drafts/TRADING_REVIEW_IMPORT_HTTP_DRAFT.md).
- Go: [Validate 카드](../docs/design/importing-usecases/validation-and-retry.md),
  [NormalizationRun](../docs/design/importing-domain/normalization-run.md),
  [ID·인계](../docs/design/importing-storage/identity-and-handover.md),
  [Worker 설계](../docs/design/normalization-worker/README.md).
- Core source 동작은 위 문서들이 고정한 `core-api` 8a537fa 관측을 따랐고 현재 `core-api`로 다시 확인하지 않았다.
- 실제 배포의 RetryPolicy·전달 정책 값과 legacy Session의 pin 분포는 확인하지 않았다.
