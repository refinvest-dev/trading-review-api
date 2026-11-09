# 구현·이관 계획

현재 구현/미구현·검증 증적의 진입점은 [IMPLEMENTATION_STATUS.md](IMPLEMENTATION_STATUS.md)다.
이 문서의 단계별 후속 이력과 현재 완료 상태를 구분한다.

## 결정과 현재 상태
기존 PostgreSQL을 사용하고 Trading Review 관련 테이블/Artifact만 Go로 이전한다.
Core와 Go의 기존 Trading Review Worker 동시 운영은 요구하지 않는다.
Core 중단 기간에는 integration이 Go에 직접 접근한다. Core 경유 연결 시 기존 Trading Review
업무/Worker는 비활성화하고 인증·중계만 사용한다. Core 전체를 종료한 채 Core 경유가 가능하다고 하지 않는다.

## 구현·이관 실행 순서 (문서 설계 단계 번호와 구분)
1. context ADR-072/서비스 경계와 이 저장소 문서 정리. wire/SQL 미확정 사항을 명시한다.
2. 기존 Kotlin 기능/테이블/migration/테스트 → Go 소유 모듈 → Acceptance ID 대응표 작성.
   기존 코드가 정본과 다르면 drift로 기록한다. 복원 계산은 Python에 유지한다.
3. Go module/toolchain·실험 CI에 이어 API/Worker 기술 실행 기반·production Runner를 구현했다. 업무 route/job은 후속이다.
4. 실제 PostgreSQL Tx 대안 spike와 boundary 검사. Scope Guard 계약을 초기부터 적용.
5. Account/Book/Import/Normalization/Publication → Compute dispatch/result/ACK → Analysis → Workflow.
6. 기존 DB migration baseline/이력 인계, compatibility와 재시작 검증 후 연결.

## DB 인계
Trading Review 실제 table/index/constraint/FK/object/key/dispatch/outbox 목록을 먼저 작성한다.
같은 DB 사용은 schema 무변경을 뜻하지 않는다. 기존 데이터/ID/version/hash 보존을 검증한다.
기존 migration을 새 도구로 처음부터 재실행하지 않는다. baseline과 service 전체 migration
순서를 정하고 모듈별 파일 소유권을 유지한다. 두 모듈의 번호 충돌을 막는다.
Member 등 Core 소유 테이블의 DDL/DML은 Go migration에 넣지 않는다.
기존 FK와 회원 삭제 연계, 진행 중 Run/Attempt/Lease/ACK, 암호화 key 접근 인계를 점검한다.
DB reset은 승인 없이 하지 않는다. 테스트는 integration DB에서만 실행한다.

## 계약/자동화 후속 작업
integration contract-sync-map/contract_sync.py/verify-contract-sync.ps1에 tradingReviewApi 추가.
문서 snapshot은 docs/context, API는 api/openapi로 충돌 없이 매핑하고 Context revision을 기록한다.
golden vectors를 byte 그대로 동기화한다. Go의 신규 wire 계약은 context에서 먼저 확정한다.
propagation/candidate/evidence workflow와 compatibility schema에 Go SHA를 포함한다.
Go remote는 정해졌지만 snapshot/전파 자동화는 미구축이다. CI checkout URL/핀·Go SHA 포함 evidence를
실제 설정과 대조하며 기존 서비스 검사 성공을 Go 전파 완료로 기록하지 않는다.
Go API/Worker start/stop/status·경로/포트 parameter·migration·E2E를 integration에 추가한다.
이번 문서 작성은 이 자동화나 서버 실행의 완료를 뜻하지 않는다.

## 구현 전 열려 있는 선택
- Tx-bound 전달은 ADR-0001로 선택. 실제 업무 binding/멱등 복구·전체 SQL 잠금 순서·snapshot/checklist 증명은 후속.
- 위임 토큰 발급/키 관리/claim/TTL/철회와 회원 상태 연계.
- 내부 Core→Go OpenAPI, 오류 호환성, 멱등성 보관 정책, 취소 endpoint/state.
- 기존 Compute credential 정책을 보존하는 Go 호출자 등록 및 최소 권한.
- 측정에 따른 timeout/메모리/staging 한도. ADR-071 초안과 승인된 정책 구분.
- 기발급 grant/진행 중 조회의 철회 정책과 purge 완료 증거.

## 3단계 조사 결과

- [Core 저장 inventory](CORE_PERSISTENCE_INVENTORY.md)와 JSON manifest에서 migration·테이블·코드를 추적한다.
- [DB 인계](DATABASE_HANDOVER.md)는 baseline 선택과 기존 Run/ACK/key 인계를 다룬다.
- [저장 경계](../docs/architecture/12-persistence-boundaries.md)와
  [Guard/잠금](../docs/architecture/13-locking-publication.md)은 신규 Analysis/Reprocessing 차이를 포함한다.
- 기존 migration에 Member 생성문이 있어 복사 금지이며 V9 result-pair uniqueness·V17 legacy count를 보존한다.
- [첫 Tx spike](TRANSACTION_SPIKE.md)의 실제 PostgreSQL 검증을 수행했다. 실제 DB catalog/history
  조사·production Tx 채택·전체 잠금 증명은 남아 있다. 문서 완료와 runtime 검증 완료를 구분한다.

## 1~3단계 상세 리뷰

[ARCHITECTURE_REVIEW.md](ARCHITECTURE_REVIEW.md)의 수정 사항과 열린 gate를 후속 작업의
입력으로 사용한다. staging 조기 ACK·Session 상태 되돌림·Raw-only의 Book 전체 무효화로
미정 계약을 우회하지 않는다. Tx/SQL/이관 실험 전 단계 완료를 runtime 검증 완료로 표시하지 않는다.

## 모듈·Guard 실험 이후

[후속 실험](SCOPE_GUARD_SPIKE.md)에서 Tx-bound 모듈 조립과 Account/Book의 삭제·발행·count·
Analysis purge 경합을 검증했다. 표본 DDL을 기존 DB migration으로 이관하지 않는다. 다음 실제
Use Case/schema 설계에서 Session/Artifact/모든 write·queue를 확장하고 production binding·선택
ADR·인증/API·이관 gate를 검증한다. API/config/health/shutdown은 아직 후속 구현이다.

## 입력·queue 확장 이후

[후속 실험](INPUT_QUEUE_SPIKE.md)에서 Session/Artifact·claim/lease·하위 inventory 경합을 확인했다.
이 실험의 JSON 입력·상태·TTL·표본 DDL을 production에 복사하지 않는다. 다음은 G01의 실제
commit/rollback 장애·DB-only retry를 검증하고 실제 schema/정본 generation·전체 writer를 대조해
production Tx 선택 ADR을 정리한다. G03~G06·API/config/health/shutdown 구현도 후속 범위다.

## Tx 장애·재시도 실험 이후

[장애 실험](TRANSACTION_RECOVERY_SPIKE.md)과 [ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md)로
Tx-bound 구현 방향·cleanup/UNKNOWN 복구·DB-only retry 규칙을 기록했다. 다음 production
최소 기반과 Runner 포팅은 실제 소비자와 함께 구현하고 observer·isolation/cleanup 설정·권위
멱등성 복구·환경별 검증을 포함한다. 실제 schema·모든 writer·G02~G06은 계속 검증한다.

## 기술 실행 기반 이후

[실행 기반](../docs/architecture/16-runtime-foundation.md)과 [검증 기록](RUNTIME_FOUNDATION_VERIFICATION.md)에
API/Worker cmd·설정/로그·pool/Runner·기술 probe·HTTP drain/join을 구현했다. 앞 절들의
API/config/health/shutdown 미구현 표시는 해당 실험 당시 상태다. 현재 Worker는 standby다.
다음은 Account/Book 정본·실제 table/FK/history·소유권과 최소 내부 API 계약을 대조하고 첫 업무
단위를 구현한다. G01 실제 binding/UNKNOWN 복구, G02 전체 Guard와 G05/G06 wire/이관 조건은 남아 있다.
기존 DB를 초기화하거나 실험 DDL을 그대로 migration으로 승격하지 않는다.

## Account/Book 조회 이후

[첫 조회](../docs/architecture/17-account-book-owner-queries.md)와 [검증 기록](ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md)에서
실제 module binding·소유자/parent/tombstone snapshot을 구현했다. integration catalog의 column/FK만
읽기 전용으로 관측했으며 public Flyway history는 확인되지 않았다. 다음은 실제 인계 DB/history와
baseline authority·archive 의미·최소 내부 인증/wire를 확정하고 생성·멱등 접수·쓰기 Guard로 확장한다.
현재 조회를 HTTP에 mount하거나 Member table/migration을 Go로 옮기지 않는다. G01~G06은 잔여 조건을 유지한다.

## 계약 초안·이력 조사 이후

context ADR-074의 [Go 검토 진입점](../docs/architecture/18-owner-query-contract-handover.md)과
[DB 조사](OWNER_QUERY_HANDOVER_REVIEW.md)를 추가했다. 추천 인증/위임·archive/read wire는 초안이며
Member authority와 실제 인계 DB history/checksum·baseline은 남아 있다. 현재 public filename 장부의
V11 이후 미기록을 이유로 migration을 실행하지 않는다. 다음은 authority protocol·키 운영과
archive/public mapping의 계약 리뷰, 실제 인계 증거 확보 뒤 HTTP/생성·멱등 접수 구현이다.

## Authority protocol/TLS 실험 이후

[19번 설계](../docs/architecture/19-member-authority.md)와 [실험](MEMBER_AUTHORITY_SPIKE.md)에서
nonce/신원 결속·매 요청 재확인·service credential 교체·취소/제한을 실제 TLS로 확인했다.
다음은 Core auth의 별도 Member access/control 상태·위임 issuer·권위 endpoint와 초기화/migration,
실제 서명/철회 snapshot·키 배포/회수·Core callback 부하를 검증하는 단계다. Go production은 이를
확인한 뒤 verifier→authority→기존 owner query로 연결한다. DB baseline/인계는 여전히 보류한다.

## 실제 위임 서명 실험 이후

[서명 검증 실험](DELEGATION_SIGNATURE_SPIKE.md)은 실제 RSA→TLS authority 요청의 결속을 확인한다.
기존 synthetic transport fixture는 그대로이며 실제 Core authority를 구현한 것이 아니다.
다음 Core 작업은 [구현 계획](CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)의 계약 채택→issuer→권위 상태와
snapshot→전용 HTTP chain→실제 철회/부하 검증 순서다. schema/운영 선택을 Go 실험 코드로 확정하지 않는다.

## E01/E02 로컬 환경 조사 이후

[관측 기록](ENVIRONMENT_HANDOVER_REVIEW.md)과 [환경별 인계 절차](../docs/design/account-book-storage/environment-handover.md)를 추가했다.
로컬 Core 후보에는 TR table이 없고 integration에는 V1~V10 fixture와 Compute 소유 table이 섞여 있다.
이것을 실제 target DB·baseline 승인·legacy inventory 완료로 확대하지 않는다. Core의 모든 TR writer 배제와
Core 인증/중계 재시작, ACK 실패/TTL·Object/DEK·backup/복구·최소 권한·설치/upgrade 리허설은 후속이다.
현재는 구현 전 설계 검토를 유지한다. 대상 확인과 정책/잔여 계약 정리를 먼저 진행하며 새 업무 코드·DDL은 작성/적용하지 않았다.
