# Import API DTO·adapter 매핑 검토

상태: 현재 public 계약의 대조와 Go 구현 설계 후보다. [9개 카드](README.md)의 C/Q/Result와
HTTP req/res는 별도 소유 타입이며 아래 표는 새 내부 OpenAPI를 정의하지 않는다.
정본은 [API 설명](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_API.md)·[core-api.yaml](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/openapi/core-api.yaml)이다.

## 세 경계와 인증

| 경계 | 현재/목표 책임 | 아직 확정하지 않은 것 |
|---|---|---|
| Browser→Core | 기존 public path/JSON·JWT Cookie·모든 command CSRF·Idempotency-Key | 공개 DTO 수정은 Context에서 먼저 |
| Core/Gateway→Go | HTTP/JSON·업로드 streaming, 서비스 인증+서명 사용자 위임을 검증한 Go actor 공급 | Import internal path/DTO/header·operation profile·정확한 timeout/오류 번역 |
| 모듈/Use Case | 작은 C/Q/Result 또는 공개 capability. 현재 Guard/소유권·Tx를 Go가 검증 | 다른 모듈이 쓸 lifecycle capability의 실제 서명 |

브라우저가 넣은 내부 identity/service header는 제거·재구성하고 raw cookie를 Go 신뢰 근거로 쓰지 않는다.
위임 검증과 current authority에 관한 ADR-073/074 draft를 구현 완료로 취급하지 않는다.
owner를 요청 body에 추가하지 않으며 Actor가 exported struct라는 이유만으로 인증 증명을 인정하지 않는다.
Core의 사전 DB owner 조회를 Go의 final Guard 대신 사용하지 않는다. Compute/grant용 internal credential은 사용자 위임과 다른 경계다.
중계 시 actor/권한·원래 operation/key·semantic payload·trace 상관관계를 유지하고 hop마다 새 사용자 요청으로 재접수하지 않는다.

## 요청 필드 매핑

| public 요청 값 | Go 입력 의미 | 검증/변환 위치 |
|---|---|---|
| path BookID/SessionID/ArtifactID | 소유 typed ID. 기존 decimal string/legacy 참조 보존 | adapter 무손실 parse→Application owner chain. float64 금지 |
| Create.sourceTimezone/reviewTimezone | 원문 IANA ID 두 개 | adapter 필수/형식, Application 허용 catalog, Domain 순수 값/불변식 |
| Create.declaredPositionMode | ONE_WAY·Book 조합 | 입력 enum과 업무 조합을 나눔 |
| Create.dataPolicyVersion | omitted/null 또는 exact immutable policy ID | Application resolve/검증·영속 pin. 재시도 시 원요청 의미 보존 |
| Create.clientRequestReference | optional nullable, 최대 100 | unknown/길이 검사와 UTF-16/Unicode 단위 호환성 검토. owner/계산 identity 대용 아님 |
| Upload.metadata | role, filename, contentType, byteSize, sha256, dialectCandidate | schema의 required 6개/unknown 거부·타입 보존. filename 선택 설명과의 충돌 별도 |
| Upload.file | raw bytes의 단일 bounded 소비 | adapter multipart·part MIME, Application stream/검증·Storage I/O. 무제한 []byte 금지 |
| Validate.body | 필수 JSON object, optional nullable targetVersionSet만 | duplicate key/추가 필드·strict version decode, 이후 exact pin 대조 |
| Retry/Delete | path/key, 현재 body schema 없음 | 새로운 version/config/cancel reason을 자동 추가하지 않음 |
| List.page/size | 기본 0/20, 0 이상/1~100 | adapter parse/default→Application 범위·checked offset |

unknown field/number stringification·`.asLong()` 기본값·`any` map으로 잘못된 입력을 정상화하지 않는다.
strict JSON scalar/duplicate key·null/omitted·Go zero value/포인터는 경계에서 명시 처리한다.
정확한 wire 버전의 수용 범위와 nullable 의미를 별도 테스트하며 모든 값을 string 또는 float64로 받지 않는다.
업로드 filename은 path/identity가 아니다. File header의 filename과 metadata를 혼동하거나 안전하지 않은 경로로 쓰지 않는다.
공개 50MiB 상한과 Core parser의 metadata 8,192-byte 제한은 성격이 다르다. 후자는 현재 구현 제한이며
새 공통 공개 상한으로 채택하지 않는다. gateway/proxy body limit·multipart overhead/stream timeout도 별도 검증한다.

## 응답 값 매핑

| Result/view 의미 | public DTO 필드·규칙 |
|---|---|
| Session 식별/고정 입력 | id, tradingBookId, sourceTimezone, reviewTimezone, declaredPositionMode, status, createdAt |
| Session 정책/버전 | dataPolicyVersion, retentionPolicy, maskingPolicyVersion, evidenceRetention, deletionPolicyVersion, versions; 실제 pin을 typed 매핑 |
| ArtifactView 최대 두 개 | id/importSessionId/role, filename nullable, contentType, byteSize, sha256, dialectCandidate, detectedDialect/schemaFingerprint nullable, uploadStatus/retentionStatus |
| Artifact 접근/근거 | rawReparseAvailable, coverage(필수 key·nullable), rawExpiresAt/uploadedAt/deletedAt. expiry equality는 접근 불가; 관측 coverage≠완전 export |
| 실행 시각 | validationStartedAt nullable, terminal completedAt. metadata 정밀도/UTC와 hash/source 시각 규칙 분리 |
| accepted publication | qualitySummary non-null, createdLedgerRevisionId·completedAt 필수. 같은 Session의 발행 report와 일치 |
| rejected | failure·completedAt, qualitySummary 필수 key+완전 report 없으면 null. Revision 없음 |
| processing failure | failure·completedAt, qualitySummary는 노출한다면 null; createdLedgerRevisionId 없음 |
| nonterminal | success quality/Revision/failure를 합성하지 않음. RECEIVED/VALIDATING status union |
| QualityReportView | qualityStatus, rowCountsByArtifactRole, ignoredNonTradingRowCounts, validationIssues, reconciliationStatusCounts, capability, excludedReasonCounts |
| ImportPage | items와 기존 PageMetadata(page,size,total). 빈 []·checked 정수·bounded 항목 |
| DeletionView | 기존 DeletionRequest의 ID/target/scope/status·generation·요청 시점 count·component 진행/시각/실패. 202≠purge 완료 |

API response는 Domain Snapshot·persistence row와 alias하지 않는다. nested map/slice는 원본 mutation을 노출하지 않는다.
ID와 큰 count/금액·시간 정밀도를 보존하며 count는 schema int64로 표현하고 금액을 float64로 바꾸지 않는다.
현재 Core는 추가 uploadedArtifactRoles/missingArtifactRoles/canValidate를 응답하지만 정본 Session schema에 정의되지 않았다.
response schema에 additionalProperties=false가 없다는 사실과 이 필드들이 정식 계약이라는 주장은 다르다.
Web 사용 여부/정본 채택·Go 포함 여부를 리뷰하며 UI 편의를 이유로 즉석 필드를 추가/삭제하지 않는다.
current canValidate가 실제 접수 권한을 보장하지도 않는다.

현재 Core Artifact mapper는 detectedDialect/schemaFingerprint/coverage를 null 고정한다. 정본의 유효 observed coverage 보존과
대조가 필요하다. 현재 DTO에 없다는 이유로 Go가 Compute의 verified coverage를 버리거나 값을 추정하지 않는다.
REJECTED의 완전 report 가능성과 V1 safe failure/null, ACCEPTED의 published quality·capability는 각각 매핑한다.
무제한 진단 배열을 임의 truncation/0으로 보정하지 않고 응답/저장 경계를 계약 리뷰로 해결한다.

## 성공 응답과 command 후 조회

Create 201/Validate·Retry 202는 Session 전체 DTO, Upload 신규 201/replay 200은 Artifact DTO,
Delete 202는 DeletionRequest다. Query는 각각 200 Session/Page/QualityReport다.
Receipt를 HTTP response로 그대로 직렬화하면 기존 full response 계약을 깨므로 mapper/orchestration을 명시한다.

Core는 create/validate/retry command 뒤 Get을 호출하고 response mapper가 publication report를 붙인다.
Go도 작은 receipt+현재 Query 조립을 우선 검토하지만 이를 "접수와 응답 전체가 동일 Tx snapshot"이라 하지 않는다.
빠른 Worker 완료·삭제로 응답 시 status가 달라지거나 후속 Query가 410/의존성 오류일 수 있다.
commit 성공 여부와 현재 resource 조회 오류를 분리하고 같은 key 복구를 지원한다.
정본의 최초/현재 replay와 201/202 description을 일관되게 설명하는 최종 internal/public mapping은 후속 Context 리뷰다.
출력 값을 안전하게 준비하려고 외부 I/O를 DB Tx에 넣거나 이미 commit된 command를 자동 재실행하지 않는다.

## operation별 현재 fingerprint

아래는 **관측한 Core 구현**이다. Go 이관 전에 정본/vector·기존 저장 mapping과 대조한다.
새 canonical request hash를 채택했다는 뜻이 아니다. owner+operationId+key는 namespace이며 payload hash가 아니다.

| operationId | 순서 있는 parts | 알고리즘 |
|---|---|---|
| createTradingImportSession | bookId decimal, sourceTimezone, reviewTimezone, mode.name, resolved policy ID, clientRequestReference 또는 빈 문자열 | A |
| uploadTradingImportArtifact | sessionId decimal, role.name, verified SHA, verified byteSize decimal, contentType, dialectCandidate | A |
| validateTradingImportSession | sessionId decimal, 요청 target canonical JSON 또는 빈 문자열, validate | B |
| retryTradingImportSession | sessionId decimal, 빈 문자열, retry | B |
| deleteTradingImportSession | sessionId decimal | A |
| deleteTradingSourceArtifact | artifactId decimal | A |

- A (`requestFingerprint`): part마다 ASCII decimal UTF-8 byte length → **NUL 1byte** → UTF-8 bytes를 누적한 SHA-256.
- B (`NormalizationInputFingerprint.hashParts`): part마다 ASCII decimal UTF-8 byte length → **colon `:`** → UTF-8 bytes를 누적한 SHA-256.

두 구현의 구분자가 다르다. Account/Book의 A 규칙을 Validate/Retry에 통일하면 기존 mapping과 달라진다.
source 버전 canonical JSON 정렬/숫자·Unicode 규칙도 Go 기본 Marshal/map sort로 대체하지 않는다.
요청 fingerprint와 V1 inputIdentity/inputSetHash·logical key·create fingerprint·result payload hash·ACK key는 모두 별개다.
filename은 upload fingerprint 밖이지만 size/type/dialect는 안이다. null/empty client reference를 같은 것으로 보는 source도
관측 사실이며 새 wire normalization을 확정한 것은 아니다.

## 오류 DTO·status와 누락

일반 실패는 기존 ErrorResponse의 code/message/traceId/retryable/details allowlist를 유지한다.
**Retry의 410은 TradingImportRetryError**로 userAction/occurredAt까지 필수이며 generic envelope로 줄이지 않는다.
SOURCE_ARTIFACT_EXPIRED→REUPLOAD_REQUIRED, RESOURCE_DELETED→NONE, retryable=false를 구분한다.
비동기 failure는 Session의 code/retryable/userAction/occurredAt이며 초기 HTTP error와 다른 shape다.

| 의미 | public 매핑 |
|---|---|
| malformed/key·인증·CSRF | 정본 400/401/403. 다른 내부 service auth 실패를 브라우저 CSRF로 표시하지 않음 |
| hidden/owned deletion | 404 RESOURCE_NOT_FOUND / 410 RESOURCE_DELETED. foreign에게 tombstone 누출 금지 |
| role/state/key payload | 해당 409 safe code. 모든 SQL unique/0 rows를 하나로 변환하지 않음 |
| 업로드 한계/type/checksum | 413 FILE_TOO_LARGE / 415 UNSUPPORTED_MEDIA_TYPE / 422 CHECKSUM_MISMATCH |
| role 누락/버전 | 422 MISSING_REQUIRED_ARTIFACT / VERSION_UNAVAILABLE 등 기존 taxonomy |
| quality 미완료 | 409 RESULT_NOT_AVAILABLE. 성공 200 null/빈 report 아님 |
| transient admission/의존성 | 503와 정본 retryable·필요 Retry-After. UNKNOWN을 미접수라고 단정하지 않음 |
| 실행 후 실패 | 202를 소급해 오류로 바꾸지 않고 Session REJECTED/PROCESSING_FAILED의 safe failure로 조회 |

현재 OpenAPI Create/List/Upload/Delete 두 operation의 responses에는 공통 lifecycle의 410이 일부 빠져 있다.
공통 문서와 operation schema의 차이를 Context에서 해결하며 Go에서 자동 새 response를 추가하지 않는다.
내부 service/위임 실패와 Core public error 번역, traceId 상관관계·HTTP transport 실패의 접수 불확실성도
internal wire 설계에 포함한다. 세부 메시지는 safe catalog로 매핑하며 err.Error()/stack/endpoint를 반사하지 않는다.

근거: [Create](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt), [Upload](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/upload/UploadTradingImportArtifactService.kt), [Validate](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/validate/ValidateTradingImportSessionService.kt), [Retry](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/retry/RetryTradingImportSessionService.kt),
[A helper](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt), [B helper](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/NormalizationInputFingerprint.kt), [Session response](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingImportSessionResponse.kt),
[Artifact response](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/artifact/TradingSourceArtifactResponse.kt), [정본 retry error](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/openapi/core-api.yaml).
