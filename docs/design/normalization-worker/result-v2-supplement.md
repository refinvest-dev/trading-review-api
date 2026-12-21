# 정규화 결과 V2와 분석 보충 입력 발행 설계

상태: **설계안**(2026-12-19). [구현 순서](#구현-순서)의 1단계([검증](../../../engineering/NORMALIZATION_DISPATCH_VERIFICATION.md#후속-지원하지-않는-결과-쌍의-선점-제외))와 2단계([검증](../../../engineering/NORMALIZATION_RESULT_VERIFICATION.md#후속-결과-v2의-domain-계산))·3단계([검증](../../../engineering/NORMALIZATION_RESULT_VERIFICATION.md#후속-결과-v2의-수신staging과-행-대조))·4단계([검증](../../../engineering/NORMALIZATION_PUBLICATION_VERIFICATION.md#후속-결과-v2의-보충-입력-저장))·5단계([검증](../../../engineering/NORMALIZATION_DISPATCH_VERIFICATION.md#후속-worker의-v2-지원))·6단계([검증](../../../engineering/IMPORT_VALIDATE_HTTP_VERIFICATION.md#후속-접수-결과-쌍의-설정))·7단계([integration 증적](https://github.com/refinvest-dev/integration/blob/4df8754b2a55bbe163b111200f0caa4494f92c98/docs/normalization-worker-main-e2e.md#결과-v2와-v1-회귀))를 반영했다. 남은 것은 8단계의 운영 설정 변경이며 배포 값은 V1이다. 두 Session과 삭제의 확인(NV2-A13·A14)은 [따로 기록했다](../../../engineering/NORMALIZATION_PUBLICATION_VERIFICATION.md#후속-결과-v2의-두-session과-삭제).
Context 정책과 migration은 바꾸지 않았다.
대조 기준은 Go `c9bfc2a`, Context `020f6d6`, Core `0fe64ec`, Compute `a1c3e52`, integration `2c6a75c`의 `origin/main`이다.
source를 읽어 확인한 내용이며 V2를 실행한 결과가 아니다.

결과 형식·hash·오류 code의 정본은 Context
[결과 무결성 V2 절](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md#v2-analytics-입력-보충-section-adr-070)(ADR-070)이고,
버전 선택의 정본은 [결과 버전 선택과 배포 전환](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_VERSIONING.md#normalization-결과-버전-선택과-배포-전환)이다.
이 문서는 Go에서의 책임 배치, 검증 순서, 저장, 전환 순서만 정한다.

## 왜 필요한가

분석은 V2 Revision에 저장된 `analyticsInputSupplement`(이하 보충 입력)가 있어야 시작할 수 있다. 지금 새 Revision은 모두 V1이므로
분석 접수는 항상 `ANALYTICS_INPUT_UNAVAILABLE`이 된다. Compute는 V1과 V2를 모두 만들 수 있지만 Go는 V1만 접수·검증·발행한다.

| 용어 | 뜻 |
|---|---|
| 결과 쌍 | `resultSchemaVersion`과 `resultHashSpecificationVersion`. `…RESULT_V1`/`…RESULT_HASH_V1` 또는 `…RESULT_V2`/`…RESULT_HASH_V2`만 유효하다. |
| 보충 입력 | ReviewUnit마다 한 행. 직접 근거 record ID, `STABLE_EPISODE_TIME` 여부, allocation별 근거 3개와 배분된 수수료·손익 |

`STREAM_V2`는 staging 행의 저장 형식 이름이며 결과 V2와 관계없다. V1 결과도 이미 이 형식으로 저장한다.

## 핵심 결정

1. 결과 쌍은 접수 때 한 번 정해 Run과 Dispatch에 저장한다. 이후 모든 단계는 저장된 쌍을 읽고, 설정을 다시 읽지 않는다.
2. 수신·검증·발행은 저장된 쌍으로 분기한다. V1 경로의 입력·hash·저장 행은 바이트 단위로 바뀌지 않는다.
3. 보충 입력은 Revision과 같은 Tx에서 기존 table `trading_ledger_analytics_supplement`에 저장한다. 새 migration은 필요 없다.
4. V1과 V2는 Revision에 저장된 쌍으로만 구분한다. 보충 행의 유무로 판단하지 않는다.
5. 모든 Worker가 V2를 지원한 뒤에만 접수 설정을 V2로 바꾼다.

## 현재 V1로 고정된 곳

아래 표는 설계 시점의 동작이다. 선점 SQL 행은 1단계에서, `domain/normalization`의 세 행은 2단계에서, reader·참조 검사·행 상한은 3단계, 발행 저장은 4단계, 제출·결과 선점의 V2 지원은 5단계에서 반영했다. 접수는 6단계에서 시작 설정의 쌍을 기록하게 됐고, 배포 값은 V1이다.

경로는 `internal/modules/tradingrecord/internal` 기준이다.

| 위치 | 현재 동작 | V2에서 필요한 변경 |
|---|---|---|
| `domain/normalization/keys.go` | `LogicalKey`가 V1 외의 쌍을 거절 | 지원하는 두 쌍을 허용 |
| `domain/normalization/admission.go` | `NewAdmission`이 V1을 직접 기록 | 입력으로 받은 쌍을 기록 |
| `application/normalization/dispatch.go` | 선점한 Run이 V1이 아니면 `RESULT_SCHEMA_UNSUPPORTED` | 두 쌍을 제출 |
| `adapter/outbound/postgres/normalization/dispatch.go` | 선점 SQL이 결과 쌍을 보지 않음 | 지원하는 쌍만 선점 |
| `adapter/outbound/postgres/normalization/result.go` | V1 결과만 선점, V1 section의 참조만 검사 | 지원하는 쌍을 선점, 보충 입력 참조 검사 추가 |
| `adapter/outbound/compute/normalization/result_reader.go` | V1에 없는 root 필드는 거절 | 쌍에 맞는 필드만 허용, 보충 행 stream |
| `domain/normalization/result.go` | section 9개와 V1 hash spec 고정 | 쌍별 section 목록과 hash spec |
| `application/normalization/receive.go` | descriptor에 적힌 section만 행 수를 제한 | 보충 행의 상한 추가 |
| `adapter/outbound/postgres/normalization/publication.go` | 보충 입력을 저장하지 않음 | V2일 때 저장과 행 수 확인 |

다음은 이미 쌍에 독립적이라 그대로 쓴다: 접수 Insert, Compute 생성 요청의 본문과 `202` 응답의 쌍 대조, 상태 조회, job 재시도의 새 Dispatch,
descriptor 대조, Revision의 쌍·count·section digest 저장, ACK.

**V1만 지원하는 Worker가 V2 Dispatch를 선점하면 그 Run은 실패로 끝난다.** Session도 `PROCESSING_FAILED`가 된다.
전환 순서가 중요한 이유다.

## 결과 쌍의 고정

| 단계 | 규칙 |
|---|---|
| 접수 | 조립부가 넘긴 쌍을 Run과 Dispatch에 저장한다. `logicalKey`에 포함되고 그 결과 `computeKey`도 달라진다. `inputSetHash`에는 넣지 않는다. |
| 같은 key 재호출, `VALIDATING` 중 새 key | 기존 Run을 반환한다. 설정이 바뀌었어도 그 Run의 쌍은 바뀌지 않는다. |
| 제출·UNKNOWN 재전송 | Run의 쌍을 보낸다. 같은 Compute key로 다른 쌍을 보내지 않는다. |
| poll·grant 갱신 | Run의 쌍과 응답의 쌍이 다르면 `RESULT_VERSION_PIN_MISMATCH` |
| Compute job 재시도 | 새 Dispatch가 Run의 쌍을 이어받는다(현재 구현). |
| 사용자 명시 Retry | Go에는 아직 없다. 구현할 때 이전 Run의 쌍을 이어받는다. 현재 설정을 쓰지 않는다. |
| 수신·발행 | descriptor, payload root, digest manifest, Run의 쌍이 모두 같아야 한다. |

DB는 이미 이를 강제한다. Core [V9](https://github.com/refinvest-dev/core-api/blob/0fe64ec32062c6d04ffbda930fb2dd784fbb28b1/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)가
두 유효 쌍의 CHECK, Dispatch와 Run의 복합 FK, 쌍 변경을 막는 trigger, 쌍을 포함한 Revision 유일성을 갖는다.

Domain에는 `ResultPinV2`와 "지원하는 쌍인가"를 답하는 함수 하나를 둔다. 교차 조합은 지원하지 않는 쌍이다.
선점 SQL은 이 목록을 parameter로 받아 **지원하지 않는 쌍을 남겨 둔다.** 결과 선점은 이미 이렇게 동작하며, 제출 선점도 같은 규칙으로 맞춘다.

## 수신과 staging

보충 입력은 한 행씩 읽어 저장한다. 전체를 메모리에 모으지 않는다.

| 저장 section | 내용 | 행 수 |
|---|---|---|
| `ANALYTICS_INPUT_SUPPLEMENT` | `schemaVersion`과 빈 배열만 가진 singleton | 1 |
| `ANALYTICS_INPUT_SUPPLEMENT_ROWS` | `reviewUnitEngineInputs`의 각 행. identity는 `reviewUnitId` | `reviewUnitCount` |

이름과 나눠 저장하는 방식은 Core와 같다. 두 번째 이름은 저장용이며 section digest에는 나오지 않는다.

- reader에 Run의 쌍을 넘긴다. V1 Run의 payload에 보충 입력이 나오면 저장하지 않고 끝까지 읽어 있었다는 사실만 남긴다.
  바로 거절하면 payload 자체가 V2인 경우와 구분할 수 없다. 판정은 [쌍과 필드](#쌍과-필드) 순서로 한다.
- 보충 입력이나 그 배열이 null이거나 다른 type이면 `RESULT_SCHEMA_UNSUPPORTED`다. 지금 reader의 object 읽기는
  `RESULT_PAYLOAD_PARSE_FAILED`를 반환하므로 이 필드는 따로 확인한다.
- 보충 행은 **받은 값을 그대로** 저장한다. 다른 section에 적용하는 소수 정규화와 배열 정렬을 적용하지 않는다.
  적용하면 잘못된 표기와 순서를 고쳐서 통과시키게 된다.
- `reviewUnitId`의 순서는 읽는 동안 검사한다. 저장한 뒤에는 원래 순서를 알 수 없다. 직전 ID와 같으면 `RESULT_ITEM_CONFLICT`,
  작으면 `RESULT_SCHEMA_UNSUPPORTED`다. 비교는 UTF-16 code unit 순서다. 전송이 다시 시작되면 첫 행부터 검사한다.
- 보충 행의 상한은 descriptor의 `counts.reviewUnitCount`다. 넘으면 다른 section의 `RESULT_COUNT_MISMATCH`가 아니라
  `EVIDENCE_REFERENCE_INVALID`로 끝낸다. ReviewUnit과 대응하지 않는 행이기 때문이다.

## 독립 검증

검증은 저장한 행을 다시 읽어서 한다. 순서는 아래와 같다.

1. 쌍과 root 필드, Run identity
2. manifest hash
3. **보충 입력의 형식, 이어서 참조 관계**
4. 실제 count와 선언된 count
5. section digest, digest manifest, `resultHash`
6. 기존 evidence 참조 검사

3을 4·5보다 먼저 두는 이유는 정본 vector의 `invalidCases`가 값을 바꾸고 hash를 다시 계산하지 않기 때문이다. hash를 먼저 보면 모두
`RESULT_SECTION_HASH_MISMATCH`가 되어 정해진 code와 달라진다. `Stage` port에 보충 입력 참조 검사를 추가해 이 순서를 Domain이 정하게 한다.

### 쌍과 필드

| 순서 | 확인 | 실패 |
|---|---|---|
| 1 | payload의 쌍이 지원하는 두 쌍 중 하나다. | `RESULT_SCHEMA_UNSUPPORTED` |
| 2 | 그 쌍이 descriptor·Run의 쌍과 같다. | `RESULT_VERSION_PIN_MISMATCH` |
| 3 | 그 쌍이 요구하는 root 필드와 정확히 같다. V1에 보충 입력이 있거나 V2에 없으면 실패다. | `RESULT_SCHEMA_UNSUPPORTED` |

2가 3보다 먼저다. 형식이 완전한 V2 payload가 V1 Run에 와도, payload의 쌍만 바뀌어도 같은 code가 된다(`TR-ACC-IMPORT-ORCH-026`).
현재 Go는 필드를 먼저 보므로 순서를 바꿔야 한다.

### 행 안에서 확인하는 것

| 항목 | 규칙 | 실패 |
|---|---|---|
| 필드 | 행과 allocation 행의 필드가 정본과 정확히 같다. null 없음 | `RESULT_SCHEMA_UNSUPPORTED` |
| `evidenceRecordIds` | unit은 1개 이상, allocation은 정확히 3개. 비어 있지 않은 문자열의 UTF-16 오름차순 | 빈 배열·순서·형식은 `RESULT_SCHEMA_UNSUPPORTED`, 중복은 `RESULT_ITEM_CONFLICT`, 3개가 아니면 `EVIDENCE_REFERENCE_INVALID` |
| `allocationEvidence` | `allocationId` 오름차순. 빈 배열 허용 | 순서는 `RESULT_SCHEMA_UNSUPPORTED`, 중복은 `RESULT_ITEM_CONFLICT` |
| allocation 근거 | unit 근거의 부분집합 | `EVIDENCE_REFERENCE_INVALID` |
| 금액 | `amount`는 정규화된 소수 문자열(`-0`·불필요한 0 없음), `sourceScale`은 0 이상 정수이며 소수 자릿수 이상 | `RESULT_SCHEMA_UNSUPPORTED` |
| `stableEpisodeTimeAvailable` | JSON boolean | `RESULT_SCHEMA_UNSUPPORTED` |

### 다른 행과 대조하는 것

SQL로 대조하고 하나라도 어긋나면 `EVIDENCE_REFERENCE_INVALID`다. 여러 unit에 걸친 `allocationId` 중복만 먼저 확인해 `RESULT_ITEM_CONFLICT`로 끝낸다.

- 보충 행과 ReviewUnit이 `reviewUnitId`로 1:1이다. 제외된 unit과 allocation이 없는 unit도 행이 있다.
- 보충 allocation과 공개 allocation이 같은 unit 안에서 `allocationId`로 1:1이다.
- `stableEpisodeTimeAvailable`이 unit `capability`의 `STABLE_EPISODE_TIME` 유무와 같다.
- unit 근거가 모두 이 결과의 record이고 unit과 `instrumentId`가 같다.
- unit 근거에 `VENUE_POSITION_SUMMARY`가 있으면 그 unit을 가리키는 match 또는 issue가 있다.
- allocation 근거는 EXECUTION·FEE·VENUE_REPORTED_PNL 하나씩이다. EXECUTION은 공개 allocation의 `recordId`이고 셋의
  `sourceExecutionKey`·`instrumentId`가 같다.
- 수수료 통화는 FEE record와, 손익 통화는 손익 record 및 Run에 고정된 그 instrument 조건의 `settlementAsset`과 같다.
- 공개 allocation의 금액이 null이 아니면 보충 금액과 `amount`·`currency`·`sourceScale`까지 같다.

수수료·손익 배분을 다시 계산하지 않는다. 빠진 값을 record나 0으로 채우지 않는다.

### count와 hash

| 항목 | V1 | V2 |
|---|---|---|
| 공개 count | 기존 10개 | **같은 10개.** 보충 입력용 count는 추가하지 않는다. |
| section digest | 9개 | 10개. `ANALYTICS_INPUT_SUPPLEMENT`가 맨 앞, `itemCount`는 항상 1 |
| digest의 hash spec, digest manifest의 쌍 | V1 | V2 |
| `manifestHashSpecificationVersion` | HASH_V1 | **HASH_V1 그대로** |
| 나머지 9개 section의 hash 입력 | — | V1과 같음 |
| `ledgerContentHash` | `CANONICAL_RECORDS` hash | 같음 |

보충 행 수 = `reviewUnitCount`, `allocationEvidence` 길이의 합 = `positionAllocationCount`는 위의 1:1 대조로 성립한다.
보충 입력의 section hash는 singleton 객체의 빈 배열 자리에 저장한 행을 순서대로 흘려 넣어 계산한다. 기존 `objectHash`가 같은 방식이다.
section hash가 맞아도 위 참조 검사를 생략하지 않는다. hash는 전송 값이 같다는 뜻이지 내용이 옳다는 뜻이 아니다.

## 발행

기존 발행 Tx에 저장 한 단계를 더한다.

```text
Revision → evidence → records → membership → review units → allocations
  → [V2만] 보충 입력, 저장 행 수 = reviewUnitCount 확인
  → Session·원본 보존 기한·Book 최신 포인터·Run·Dispatch → ACK → audit → staging 삭제 → COMMIT
```

- `trading_ledger_review_units`를 참조하는 FK가 있으므로 review unit 뒤에 저장한다. `engine_input_json`에는 검증한 staging 행을 그대로 복사한다.
- 보충 저장이나 행 수 확인이 실패하면 Revision·최신 포인터·ACK를 포함한 전체가 rollback된다.
- Revision 행에는 지금처럼 쌍, `counts_json`, 10개 digest를 저장한다. 보충 입력의 section hash가 여기에 남아 나중에 대조할 수 있다.
- 검증과 발행은 같은 선점 안에서 이어지고 staging 쓰기는 lease 소유자만 하므로, Tx 안에서 참조 검사를 다시 하지 않는다.
  보류했다가 다시 선점하면 처음부터 다시 검증한다. Core는 Tx 안에서 한 번 더 검사한다.
- 보충 내용은 공개 응답, 로그, trace, audit에 넣지 않는다.

## ReviewUnit이 없는 V2

정상 결과다. 보충 입력은 `{"schemaVersion":"TRADING_ANALYTICS_INPUT_SUPPLEMENT_V1","reviewUnitEngineInputs":[]}`이고
section hash는 `b6eb757705fa0c70582029e2e9d3301cc47b08c6a820c6a97698cea99a2429de`다(JCS 문자열의 SHA-256을 직접 계산한 값).

| 저장 상태 | 쌍 | 보충 행 | 분석 입력 |
|---|---|---|---|
| V1 Revision | V1 | 0 | 없음. `ANALYTICS_INPUT_UNAVAILABLE` |
| ReviewUnit이 없는 V2 | V2 | 0 | 있음(빈 배열) |
| ReviewUnit이 n개인 V2 | V2 | n | 있음 |
| V2인데 행 수가 `reviewUnitCount`와 다름 | V2 | ≠ n | 저장 이상. 사용할 수 없음 |

읽는 쪽은 쌍을 먼저 보고 행 수를 `counts_json.reviewUnitCount`와 비교한다. 빈 V2를 분석할 때의 결과는 분석 정책이 정한다.
보충 입력의 record ID는 그 Revision의 membership을 거쳐 evidence ID까지 맞춰 찾는다. 같은 `recordId`의 행이 Session마다 있을 수 있다(ADR-101).

## 기존 V1

- 진행 중인 V1 Run은 설정을 바꾼 뒤에도 V1으로 끝난다. V1 검증 경로를 유지한다.
- 발행된 V1 Revision과 hash는 바꾸지 않는다. 보충 행을 만들거나 record에서 추정하지 않는다.
- 실패한 V1 Session은 재시도해도 V1이다. V1 Revision을 분석 가능하게 하려면 새 Run과 새 V2 Revision을 만드는 명시적 재처리가 필요하다.
  Go에는 아직 없다.
- V1 신규 생산 종료와 V1 reader 제거는 별도 결정이다.

## 삭제

보충 입력은 Revision의 일부이며 소유자·보존·삭제 범위가 같다.

| 삭제 | 현재 | 필요한 일 |
|---|---|---|
| Book, Account | 공용 정리 목록이 보충 행을 review unit보다 먼저 지우고 부재 확인에도 포함한다. | 코드 변경 없음. Go가 발행한 V2 자료로 확인했다. |
| ImportSession | [실행 설계](../workflow-deletion-storage/import-session-execution.md#db-정리-tx) 3단계가 대상 Revision의 보충 행을 지운다. | 다른 Session의 보충 행이 남는 것을 확인했다. |
| 원본만 삭제 | Revision을 남긴다. | 보충 행도 남는 것을 확인했다. |
| 발행 전 삭제 접수 | 결과를 폐기하고 staging을 지운다. | 변경 없음. 보충 staging도 같은 Run 행이다. |

Run이 실패하거나 폐기되면 보충 staging은 기존 staging 정리가 함께 지운다.

## DB 소유와 권한

물리 DDL은 Core Flyway가 소유하고, 이 table에 쓰는 업무 주체는 정규화 Worker다.
Core [V8](https://github.com/refinvest-dev/core-api/blob/0fe64ec32062c6d04ffbda930fb2dd784fbb28b1/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)은
`(revision_id, review_unit_id)` PK, Revision과 review unit FK, UPDATE를 막는 trigger를 갖는다.

| 역할 | `trading_ledger_analytics_supplement` 권한 |
|---|---|
| 정규화 Worker | INSERT, SELECT(행 수 확인) |
| 삭제 Worker | SELECT, DELETE |
| 앞으로의 분석 입력 reader | SELECT |
| API, 그 밖의 역할 | 없음. UPDATE는 누구에게도 주지 않는다. |

Go와 Core의 migration에서 이 table에 대한 서비스 역할 GRANT를 찾지 못했다. 실제 운영 역할의 권한은 확인하지 않았으며 적용은 운영 작업이다.
권한이 없으면 모든 V2 발행이 rollback되고 재시도 예산 뒤 실패하므로, 켜기 전에 확인한다.

V8이 막지 않는 것은 두 가지다. V1 Revision에 보충 행을 넣는 것과, 행 안의 `allocationId`가 공개 allocation과 다른 것이다.
발행 전 검증이 막으며, DB 제약 추가는 [열린 결정 4](#열린-결정)로 남긴다.

## V2 선택을 켜는 방법

### 설정

owner runtime의 `importValidateSettings`에는 필수 항목 `resultVersionPin`이 있다.

```json
"resultVersionPin": {
  "resultSchemaVersion": "TRADING_NORMALIZATION_RESULT_V1",
  "resultHashSpecificationVersion": "TRADING_NORMALIZATION_RESULT_HASH_V1"
}
```

- 기존 항목처럼 기본값이 없다. 빠졌거나 교차 조합이면 API가 시작하지 않는다.
- 선택 근거는 배포 설정이고 기록은 Run에 저장된 쌍이다. Compute 버전이나 요청 본문에서 고르지 않는다.
- 필수 항목이므로 이 변경이 들어간 API를 올릴 때 설정 파일도 함께 바꿔야 한다. integration의
  `scripts/owner_query_import_validate_e2e.py`가 이 설정을 만들므로 같은 시점에 수정한다.

### 켜기 전에 확인할 것

1. Context 개정: Versioning의 "초기 신규 접수 정책은 V1/V1"과
   [ADR-099 정책](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_IMPORT_VALIDATE_POLICY.md)의 같은 문장.
   [ADR-104](https://github.com/refinvest-dev/context/blob/6cb10b753baa4071a29981e3bdcb793b26d75a46/docs/TRADING_REVIEW_NORMALIZATION_V2_ADMISSION_POLICY.md)가 이 개정이며 2026-12-22에 채택됐다. 채택은 V2 활성화가 아니다.
   ADR-104의 켜기 조건은 V1에서 처리하던 ReviewUnit 규모를 V2에서 거절하지 않는 것을 포함한다([크기 한도](#크기-한도)).
2. **모든** Go 정규화 Worker가 V2를 지원한다. API는 Worker의 버전을 알 수 없으므로 운영에서 확인한다.
3. 같은 DB의 Core 정규화 scheduler가 꺼져 있다([Worker 전환 조건](go-takeover-plan.md#전환-조건)).
4. 연결된 Compute가 V2 생성을 지원하고, DB에 Core V8·V9가 적용됐으며 위 권한이 있다.
5. V2 서비스 E2E가 통과했다. [integration 증적](https://github.com/refinvest-dev/integration/blob/4df8754b2a55bbe163b111200f0caa4494f92c98/docs/normalization-worker-main-e2e.md#결과-v2와-v1-회귀)은 ReviewUnit 1개를 만드는 로컬 실행이고 Go Worker의 DB 역할이
   superuser였다. 4의 운영 권한은 이 실행으로 확인되지 않는다.
6. 아래 크기 한도를 실제 규모로 측정했다.

### 켜기와 되돌리기

Worker를 먼저 모두 올리고, 그다음 API 설정을 V2로 바꿔 재기동한다. 교체 중 API마다 설정이 달라도 쌍은 Run마다 고정되므로 자료는 섞이지 않는다.

되돌릴 때는 순서가 반대다. API 설정을 V1으로 바꾸고, 진행 중인 V2 Run이 끝난 것을 확인한 뒤 Worker를 내린다.
이미 발행된 V2 Revision은 그대로 둔다.

### 크기 한도

2026-12-21~22에 로컬 격리 DB에서 측정했다([기록](../../../engineering/NORMALIZATION_RESULT_SIZE_VERIFICATION.md)). 동시 실행 없는 값이며
운영 성능이 아니다.

| 항목 | 측정 |
|---|---|
| payload | allocation당 V1 약 3.0~3.1 KB, V2 약 3.7~3.8 KB. 50 MiB는 V1 약 17,000건, V2 약 13,900건(외삽) |
| 항목 한도 | ReviewUnit 4 MiB, V2 보충 행 8 MiB. 두 쌍 모두 ReviewUnit 하나의 allocation 9,844건까지 통과하고 9,845건은 ReviewUnit 한도에 걸린다. 9,844건의 보충 행은 6,339,777 byte다. |
| 검증 시간 | 참조 검사 네 개를 바꾼 뒤 1×6,512에서 V1 14초, V2 18초, 137×100에서 24초다. 바꾸기 전 1×6,512 V2는 601초였다. 1×9,844 V2는 검증 10~11초, 수신부터 발행까지 21~26초다. |
| 남은 참조 검사 | 2026-12-22에 세 개를 더 바꿔 2,800×4 V2의 통계 없는 검증이 172초에서 7초, 1×9,844 V2의 검증이 6~7초가 됐다. issue가 많은 결과의 `evidence.issues`는 통계가 없으면 제곱으로 늘어난다([남은 검사](../../../engineering/NORMALIZATION_RESULT_SIZE_VERIFICATION.md#남은-검사)). |
| 발행 Tx와 Book 잠금 | V1과 V2가 비슷하다. 6,512~9,844건에서 9초 이내, 13,700건에서 14~20초다. |

한 ReviewUnit의 allocation이 9,844건을 넘으면 V1과 V2 모두 항목 한도에 걸린다. 이 한도를 넘으면
`TEMPORARY_DEPENDENCY_FAILURE`로 5번 시도한 뒤 실패한다. 수신 작업이 lease(기본 15분)의 90% 안에 끝나지 않아도 같은
[재시도 예산에 기록한다](../../../engineering/NORMALIZATION_RESULT_VERIFICATION.md#후속-lease-안에-끝나지-않는-결과).

보충 행은 한 unit의 모든 allocation 근거를 담아 ReviewUnit보다 빨리 커지므로 항목 한도를 따로 둔다
([8 MiB 결정과 측정](../../../engineering/NORMALIZATION_RESULT_SIZE_VERIFICATION.md#보충-행-한도-8-mib)).
ReviewUnit 4 MiB와 `maxAcceptedPayloadBytes` 52,428,800은 유지한다. 결과 전체의 한도에는 V1과의 차이가 남는다.
ReviewUnit 여러 개의 allocation 합계가 약 14,000~17,200건이면 V1만 50 MiB 안이다(외삽).

## 구현 순서

각 단계는 별도 PR이다. 6단계까지 접수는 V1이다.

| 순서 | 변경 | 확인 |
|---|---|---|
| 1 | (반영) 제출 선점이 지원하지 않는 쌍을 남겨 두게 변경. 지원 목록은 V1 | 직접 넣은 V2 Dispatch가 `PENDING`으로 남고 실패하지 않는다. |
| 2 | (반영) Domain: `ResultPinV2`, 쌍을 받는 접수 계산, 쌍을 필드보다 먼저 비교, 쌍별 section·digest, 보충 행 형식 검증 | 정본 V1·V2 vector. V1 `logicalKey`·`computeKey`·hash 불변 |
| 3 | (반영) reader와 staging: 쌍별 root 필드, 보충 행 stream·순서·상한, 참조 검사 SQL | PostgreSQL에서 정본 `invalidCases` 5개와 행별 실패 |
| 4 | (반영) 발행: 보충 저장과 행 수 확인. test schema에 V8 table·FK·trigger 추가 | 원자성, 빈 V2, V1 불변 |
| 5 | (반영) Worker의 지원 목록에 V2 추가 | 직접 넣은 V2 Run이 제출부터 ACK까지 끝난다. |
| 6 | (반영) 접수 설정 `resultVersionPin`. 모든 환경의 값은 V1 | 누락·교차 조합에서 시작 거절, 재호출 시 기존 쌍 유지 |
| 7 | (반영) integration: 실제 Compute로 V2 서비스 E2E, V1 회귀 | 아래 수용 조건의 서비스 항목 |
| 8 | Context 개정 뒤 운영 설정 변경 | 켜기 전 확인 목록 |

1을 먼저 배포하면 그 뒤의 Worker는 V2를 모르는 상태에서도 V2 Run을 실패시키지 않는다. 2~4는 접수·선점이 V1이라 동작 경로가 열리지 않는다.
Context 개정은 구현을 막지 않지만 8보다 먼저여야 한다.

## 수용 조건

정본 ID는 `TR-ACC-IMPORT-INTEGRITY-017~020`, `TR-ACC-IMPORT-ORCH-023·025·026`, `TR-ACC-ANALYSIS-047`이다.
아래는 이 설계의 확인 항목이다. 실행한 범위는 각 단계의 검증 기록을 따르며, 항목 전체의 수용 판정은 하지 않았다.

| ID | 조건 | 통과 기준 |
|---|---|---|
| NV2-A01 | 정본 V1·V2 vector | section·manifest·result hash가 같고 `invalidCases` 5개의 code가 같다. |
| NV2-A02 | V1 접수·발행 회귀 | key·hash·저장 행이 변경 전과 같고 보충 행이 없다. |
| NV2-A03 | 설정을 V1에서 V2로 바꾼 뒤 같은 key와 새 key로 재호출 | 진행 중이던 Session은 기존 V1 Run을 반환한다. 새 Session만 V2다. |
| NV2-A04 | V2 Run의 UNKNOWN 재전송, grant 갱신, job 재시도 | 모든 요청과 새 Dispatch의 쌍이 V2다. |
| NV2-A05 | V1 Run에 V2, V2 Run에 V1: descriptor만, payload의 쌍만, 형식이 완전한 다른 쌍의 payload | 모두 `RESULT_VERSION_PIN_MISMATCH`. Revision·`PERSISTED` ACK 없음 |
| NV2-A06 | V1에 보충 입력 추가, V2에서 누락·null·추가 필드 | `RESULT_SCHEMA_UNSUPPORTED` |
| NV2-A07 | 보충 행·allocation·근거의 순서 변경, 중복 | 순서는 `RESULT_SCHEMA_UNSUPPORTED`, 중복은 `RESULT_ITEM_CONFLICT`. 내용이 같은 중복 행도 거절한다. |
| NV2-A08 | 참조 규칙을 하나씩 어기고 **hash를 다시 맞춘** 결과 | `EVIDENCE_REFERENCE_INVALID`. hash만 검사하는 구현은 통과하지 못한다. |
| NV2-A09 | `-0`, `1.50`, scale보다 긴 소수, 빠진 금액, 실제 0 | 실제 0만 통과한다. |
| NV2-A10 | 보충 저장 실패, 행 수 불일치 주입 | Revision·포인터·Session·ACK가 모두 없고 재시도로 한 번만 발행된다. |
| NV2-A11 | ReviewUnit이 없는 V2, 제외 unit, allocation이 없는 unit | 각각 행 0개, 1개, `allocationEvidence=[]`인 1개로 발행된다. |
| NV2-A12 | 발행된 보충 행 | UPDATE가 거절되고, 저장 행으로 다시 계산한 section hash가 Revision의 digest와 같다. |
| NV2-A13 | 같은 거래를 가진 두 Session의 V2 | 각 Revision의 보충 근거가 자기 membership의 evidence로 이어진다. |
| NV2-A14 | Book·Account·Session 삭제, 원본만 삭제 | 앞의 셋은 대상의 보충 행만 없어진다. 원본만 삭제하면 남는다. |
| NV2-A15 | V1만 지원하는 Worker와 V2 Run | Run이 남아 있고, V2 Worker가 이어서 끝낸다. |
| NV2-A16 | 지원 최대 규모 | parser 한도, 발행 Tx 시간, 참조 검사 시간을 기록한다. |
| NV2-A17 | 실제 Compute와 서비스 E2E | V2 Run이 `ACCEPTED`, ACK `ACKNOWLEDGED`, 보충 행 수가 ReviewUnit 수와 같다. V1 시나리오도 통과한다. |

test는 격리된 integration DB에서만 실행한다. 사용자 자료가 있는 로컬 DB를 대상으로 쓰지 않는다.

## 열린 결정

| # | 결정 | 권장 | 소유 | 막는 단계 |
|---|---|---|---|---|
| 1 | V2 선택을 어디에 둘 것인가 | 위의 필수 시작 설정. 코드 상수는 되돌리려면 다시 배포해야 하고, DB 값은 새 관리 경로가 필요하다. | Go | 6 |
| 2 | 선택 정책의 버전을 Run에 따로 저장할 것인가 | 결정됨: 저장하지 않는다. Run의 쌍이 선택 기록이다([ADR-104](https://github.com/refinvest-dev/context/blob/6cb10b753baa4071a29981e3bdcb793b26d75a46/docs/TRADING_REVIEW_NORMALIZATION_V2_ADMISSION_POLICY.md)). | Context | — |
| 3 | Core와 Context가 다른 오류 code | Context와 vector를 따른다. 빠진 unit·allocation 행은 Core가 `RESULT_COUNT_MISMATCH`, 정본(`TR-ACC-IMPORT-INTEGRITY-018`)이 `EVIDENCE_REFERENCE_INVALID`다. `evidenceRecordIds`의 정렬 위반은 Core가 `EVIDENCE_REFERENCE_INVALID`, 정본이 `RESULT_SCHEMA_UNSUPPORTED`다. Core 수정은 별도 작업이다. | Go, Core | 3 |
| 4 | V8에 DB 제약을 더할 것인가 | 결정됨: 더하지 않는다. 발행 전 전체 검증, 검증한 행의 원자 발행, UPDATE 금지로 `allocationId`의 1:1을 강제한다. [ADR-104](https://github.com/refinvest-dev/context/blob/6cb10b753baa4071a29981e3bdcb793b26d75a46/docs/TRADING_REVIEW_NORMALIZATION_V2_ADMISSION_POLICY.md)가 이 방식을 채택하고 Persistence 정본의 unique 제약 문장을 바꿨다. | Context, Core | — |
| 5 | 손익 통화를 `settlementAsset`과도 비교할 것인가 | 비교한다. 정본의 규칙이다. Core와 Compute의 검증은 손익 record의 통화와만 비교한다. | Go | 3 |
| 6 | 발행 Tx 안에서 참조 검사를 반복할 것인가 | 반복하지 않는다. 행 수만 확인해 Book 잠금 시간을 늘리지 않는다. | Go | 4 |
| 7 | 항목 4 MiB 한도와 `maxAcceptedPayloadBytes` | 반영: 보충 행만 8 MiB로 올렸다([측정](#크기-한도)). 결과 전체 한도의 V1·V2 차이를 받아들일지와 남은 `evidence.issues` 검사는 켜기 전에 판단한다. | Go, 운영 | 8 |
| 8 | 기존 V1 Revision의 분석 | 자동 변환하지 않는다. 명시적 재처리를 별도로 설계한다. | Context, Go | — |
| 9 | Core의 신규 접수도 V2로 바꿀 것인가 | 바꾸지 않는다. 전환 뒤 신규 접수는 Go가 맡는다. | Core | — |

## 확인하지 않은 것

- 서비스 E2E의 [확인하지 않은 범위](https://github.com/refinvest-dev/integration/blob/4df8754b2a55bbe163b111200f0caa4494f92c98/docs/normalization-worker-main-e2e.md#확인하지-않은-범위). 여러 ReviewUnit, 보충 행의 내용과 hash, 제한된 DB 역할 등이다.
- 큰 결과의 동시 수신, heap·disk 사용량, 운영과 같은 DB의 시간([측정 기록](../../../engineering/NORMALIZATION_RESULT_SIZE_VERIFICATION.md#확인하지-않은-것)).
- 운영 DB의 역할·권한과 적용된 migration 버전.
- 사용자 명시 Retry와 재처리. 두 기능은 이 설계의 범위가 아니며 결과 쌍의 계승 규칙만 정했다.

## 근거

- Core: [접수 시 V1 선택과 retry 계승](https://github.com/refinvest-dev/core-api/blob/0fe64ec32062c6d04ffbda930fb2dd784fbb28b1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationAdmissionFactory.kt)·[staged 검증](https://github.com/refinvest-dev/core-api/blob/0fe64ec32062c6d04ffbda930fb2dd784fbb28b1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/NormalizationStagedResultVerifier.kt)·[보충 입력 참조 SQL](https://github.com/refinvest-dev/core-api/blob/0fe64ec32062c6d04ffbda930fb2dd784fbb28b1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[발행](https://github.com/refinvest-dev/core-api/blob/0fe64ec32062c6d04ffbda930fb2dd784fbb28b1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[분석 입력 조립](https://github.com/refinvest-dev/core-api/blob/0fe64ec32062c6d04ffbda930fb2dd784fbb28b1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt)
- Compute: [보충 입력 생성](https://github.com/refinvest-dev/compute-api/blob/a1c3e52fbf5d3eb17bb3f33236f5606ff6025bc9/src/refinvest/application/normalization_payload.py)·[결과 검증](https://github.com/refinvest-dev/compute-api/blob/a1c3e52fbf5d3eb17bb3f33236f5606ff6025bc9/src/refinvest/contracts/normalization/result_integrity.py)
- Context: [V2 vector](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/fixtures/trading-normalization/result-integrity-v2.json)
- integration: [V1 pin E2E와 V2 상태](https://github.com/refinvest-dev/integration/blob/2c6a75cb35441887b171ea8fa434e0e5d87ad9d2/docs/TRADING_NORMALIZATION_RESULT_VERSION_PIN_E2E.md)·[Go Worker V1 서비스 E2E](https://github.com/refinvest-dev/integration/blob/2c6a75cb35441887b171ea8fa434e0e5d87ad9d2/evidence/normalization-worker-main/2026-12-19-service-e2e.json)
