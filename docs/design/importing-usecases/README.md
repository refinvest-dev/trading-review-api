# Import Use Case·API 상세 검토안

상태: **구현 전 설계 검토안**. 제품 정본·현재 Core source·Go 권장안을 구분한다.
기준: Go `4301c8221dab9e117a2626c913ed54a1480dbf46`, Context `8351e18e83c981d0199d14c74b165233ce82bd21`, Core `8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`.
Domain 카드 다음 단계이며 새 업무 코드·DDL·OpenAPI·정책을 적용하지 않는다.

[CreateImportSession 착수 범위](../import-create-implementation.md)와 [ADR-084 연결](../../../engineering/IMPORT_CREATION_POLICY_REVIEW.md)을 먼저 확인한다. Create pin/replay·scalar 100·ACTIVE parent·Tx 보장은 채택됐고 ADR-076 전체·실제 provider/Store/HTTP·업무 구현 전환은 별도다.

## 읽기와 범위

1. [Domain 카드](../importing-domain/README.md)와 [공통 입출력 규칙](../../architecture/28-usecase-api-boundaries.md).
2. [생성·업로드](create-and-upload.md): CreateImportSession, UploadImportArtifact.
3. [검증 접수·명시 retry](validation-and-retry.md): ValidateImportSession, RetryImportSession.
4. [조회·삭제](queries-and-deletion.md): GetImportSession, ListImports, GetImportQualityReport, DeleteSourceArtifact, DeleteImportSession.
5. [API 매핑](api-mapping.md): public DTO·내부 HTTP의 미확정 부분·오류·응답 조립.
6. [source 차이·미실행 계획](review-and-acceptance.md): 고정 근거와 다음 저장 상세화 범위.

아래는 현재 **Web→Core public API**다. 목표는 Core의 인증/CSRF·HTTP 중계, Go의 업무 종단이다.
Core 잠정 중단 후 기존 Trading Review writer/worker는 비활성화하고 Go가 맡는다. 이중 업무 쓰기 운영을 요구하지 않는다.
같은 PostgreSQL의 TR 테이블만 인계하며 다른 서비스 테이블을 Go Store에 포함하지 않는다.
Core→Go 내부 Import wire는 아직 없다. ADR-074/075의 Account/Book 초안을 Import에 확대하지 않는다.

| Go 카드 이름 | 정본 operationId | public 성공 | Application 소유 |
|---|---|---|---|
| CreateImportSession | createTradingImportSession | POST /trading-books/{tradingBookId}/imports → 201 | TradingRecord |
| UploadImportArtifact | uploadTradingImportArtifact | POST /trading-import-sessions/{importSessionId}/artifacts → 201/200 | TradingRecord |
| ValidateImportSession | validateTradingImportSession | POST /trading-import-sessions/{importSessionId}/validation → 202 | TradingRecord |
| RetryImportSession | retryTradingImportSession | POST /trading-import-sessions/{importSessionId}/retry → 202 | TradingRecord |
| GetImportSession | getTradingImportSession | GET /trading-import-sessions/{importSessionId} → 200 | TradingRecord |
| ListImports | listTradingImports | GET /trading-books/{tradingBookId}/imports → 200 page | TradingRecord |
| GetImportQualityReport | getTradingImportQualityReport | GET /trading-import-sessions/{importSessionId}/quality-report → 200 | TradingRecord |
| DeleteSourceArtifact | deleteTradingSourceArtifact | DELETE /trading-source-artifacts/{artifactId} → 202 | TradingRecord lifecycle; 필요 시 Workflow 연결 |
| DeleteImportSession | deleteTradingImportSession | DELETE /trading-import-sessions/{importSessionId} → 202 | Workflow + 모듈 lifecycle |

일반 CancelImport·artifact 교체·목록의 Run history·새 reparse/reprocessing endpoint는 추가하지 않는다.
Worker dispatch/poll/result/publication/ACK는 접수의 후속이며 이번 9개 HTTP 카드와 별도 실행 명세다.

## C/Q·Result와 실제 caller

기본은 `Execute(ctx, Command/Query) (Result, error)`다. ctx는 첫 인자이며 취소/deadline/trace를 전달한다.
작업 의존성/DB Tx/업무 입력은 Context로 감추지 않는다. immutable 값 struct와 실제 소비자 기준 작은 인터페이스·함수 주입을 사용한다.
모든 Use Case의 interface·BaseCommand·generic Result·handler bus·공통 Aggregate 부모는 만들지 않는다.

| 값 | 출처·권위 | 제외 |
|---|---|---|
| Actor/OwnerScope | 서비스 인증·서명 위임·필요한 authority 검증 경로에서 공급 | client ownerId·raw JWT·cookie·caller가 만든 인증 증명 |
| BookID/SessionID/ArtifactID | path의 무손실 ID, 내부 typed ID | float64 경유, venue account UID 대용 |
| IdempotencyKey | command header; owner+정본 operationId namespace | trace/Compute key·Run ID로 대체 |
| 입력/optional | 명시 DTO 변환·문자열 원문·미지정/null 의미 | HTTP 객체·DB row·mutable Aggregate |
| Result | 성공 receipt 또는 immutable 조회 projection | status/header/error envelope·SDK 오류 |

Command 반환은 최소 receipt를 우선 권장한다. Create/Validate/Retry의 SessionID를 반환한 뒤 같은 요청 안의
현재 조회로 public full Session 응답을 조립할 수 있다. Core도 command와 get을 연속 호출한다.
RunID는 실제 caller가 필요할 때만 receipt에 추가하며 public 응답에 자동 노출하지 않는다.
Upload의 `Created`는 201/200을 결정하는 업무 결과이므로 ArtifactView와 함께 반환할 이유가 있다.
Delete는 DeletionView를 반환한다. 동일 의미 Result는 재사용하고 이름만 다른 wrapper를 강제하지 않는다.

```text
inbound HTTP: request DTO/path/query/header + 검증된 actor
  → C/Q → Application → receipt/view 또는 error
  → 필요 시 허용된 Get Query로 응답 조립 → response DTO
```

Command commit 뒤 조회 실패는 **접수 취소가 아니다**. 조회 전 삭제·상태 진전·응답 유실을 고려한다.
같은 key로 현재 접근 정책 아래 복구하며 새 key로 중복 접수하지 않는다. 202가 응답 시점에도 반드시
VALIDATING임을 보장한다고 설명하지 않는다. 정확한 replay response/후속 조회 실패의 wire 의미는 API 리뷰 항목이다.

입출력은 실제 소비자에 따라 내부 inbound port에 두고 공개 조립이 필요한 capability만 contract로 노출한다.
public contract가 같은 의미 DTO를 제공하면 직접 사용한다. contract가 nested Domain을 import하거나
HTTP req/res와 alias하지 않는다. 파일·package는 [분리 규칙](../../architecture/22-package-organization.md)을 따른다.
제안 경계는 importing(create/upload/get/list), normalization(validate/retry), lifecycle(deletion)이며
현재 소비자 없는 폴더·Reader/Store·adapter를 미리 만들지 않는다.

## 공통 Guard·Tx·멱등성

Go가 Account→Book→Session→Artifact의 owner/참조·현재 Guard/Generation/Tombstone을 최종 검증한다.
읽기 preflight는 stream 낭비를 줄이지만 최종 쓰기 권한이 아니다. command-side Aggregate SELECT도 Store 책임이다.
일반 조회는 Reader projection으로 충분하며 불변식 검증만을 위해 전체 Run history를 Restore하지 않는다.

DB-only 접수는 결과/Run/Dispatch·멱등 mapping을 같은 실제 Tx에 저장한 뒤 성공한다.
[ADR-0001](../../adr/0001-transaction-bound-capabilities.md)의 Tx-bound capability를 적용한다.
현재 Runner의 Scope를 Command에 넣거나 원안의 Context Tx lookup을 다시 전제하지 않는다.
잠금은 Account→Book→Session, 필요 Run/Artifact·멱등 row의 순서를 전체 writer graph로 확정할 후보이며 SQL 채택은 후속이다.
ID 사전 발급은 접수가 아니다. Snowflake allocator를 business Runner 안에서 중첩 호출하지 않으며 gap은 허용한다.

모든 command key는 ASCII `[A-Za-z0-9._~-]` 1~128자다. replay에도 현재 권한/삭제를 검사하되,
삭제 접수의 replay/control은 정상 resource 조회와 다른 DeletionRequest 권한 경로로 처리한다.
transport record 최소 24시간·Aggregate 수명 logical mapping·180일 deletion ledger를 보존한다.
현재 source의 operation별 fingerprint는 [상세 표](api-mapping.md)에 기록하며 새 Go JSON hash로 바꾸지 않는다.
UNKNOWN은 같은 key/unique fence·권위 DB 상태로 해결한다. 새 connection SELECT 0건만으로 rollback을 확정하지 않는다.

## 오류·시간·취소·trace

[오류 규약](../../architecture/24-error-contracts.md)에 따라 Domain 불변식/port 실패/Application 문맥을
errors.Is/As로 판별하고 inbound에서 정본 ErrorResponse로 매핑한다. Restore 저장 이상·driver/CAS 실패를
전부 사용자 입력 오류/409로 덮지 않는다. panic은 정상 업무 분기가 아니며 err.Error()를 응답하지 않는다.

absent/foreign은 404, 소유자의 tombstone은 410이다. 인증/인가 범위를 payload 전체 읽기·Storage 접근보다 먼저 검사한다.
새 요청의 형식 검사는 adapter에서 하되 foreign resource에 상세 parsing/상태 정보를 노출하지 않는 순서도 검증한다.
명세에 없는 status/header/message·취소 enum은 context에서 먼저 설계한다.

| 수명 | 의미 |
|---|---|
| request/중계 timeout | upload 또는 짧은 접수/조회 응답의 예산. 장기 Run 수명 아님 |
| Compute HTTP timeout | 한 제출/poll/다운로드 요청의 한계. job 실패 확정 아님 |
| retry budget·attempt/run 정책 | 접수 시 고정된 정책/시각과 영속 실행 이력으로 복구. ADR-071 hard deadline 미채택 |
| worker lease | 작업 선점/현재 attempt 권한. request deadline/전체 Run budget 대용 아님 |
| raw TTL | 실제 재읽기 권한 만료. 실행 재시작/브라우저 retry로 연장하지 않음 |

commit 전 취소는 rollback/외부 임시 리소스 cleanup을 시도한다. commit 후 browser abort는 Run/삭제 취소가 아니다.
Worker는 요청 ctx/JWT 대신 영속 owner·pin·checkpoint와 현재 Guard를 사용한다.
명시 취소 기능을 추가하려면 별도 계약이 필요하며 이번에는 삭제 요청의 차단·무효화와 혼동하지 않는다.
traceparent/tracestate로 중계하고 Worker는 실행 trace를 연결한다. trace는 인증/멱등성 근거가 아니다.
오류 traceId와 실행 trace 연결을 검증하며 key·filename·raw bytes·거래값·signed URL/token을 로그/baggage에 넣지 않는다.

정본: [API](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_API.md), [OpenAPI](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/openapi/core-api.yaml),
[서비스 경계](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_SERVICE_BOUNDARY.md), [UseCases](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/USECASES.md).
