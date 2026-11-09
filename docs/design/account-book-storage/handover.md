# Account·Book DB 인계·검증 계획

상태: **적용 전 계획·확정 인계 DB 미검증**. 최초 작성은 source/문서 대조였으며,
후속 [E01/E02 조사](environment-handover.md)에서 로컬 Core 후보/integration catalog·집계를 읽기 전용으로 확인했다.
DDL/DML·migration/baseline·ID seed·purge·운영 중단/복구는 실행하지 않았다.
[기존 인계 계획](../../../engineering/DATABASE_HANDOVER.md)과 [readiness 조사](../../../engineering/MIGRATION_READINESS_REVIEW.md)의
역사적 증적을 현재 DB 조사로 재분류하지 않는다.

## 현재 schema/source 대조

| 대상 | source 사실 | 인계/설계 gate |
|---|---|---|
| Account/Book | V1 bigint identity, owner Member FK, Book (account_id,owner) composite FK·MVP CHECK·version 0 | 실제 column/type/default/FK/trigger와 owner/venue·lifecycle/generation 확인 |
| metadata | V1 TIMESTAMPTZ, Core helper +500ns 후 microsecond truncate | 실제 target precision과 최초 응답/replay/기존 값 왕복; 새 metadata 반올림 후보 검증 |
| 멱등성 | owner/operation/key PK, fingerprint·nullable resource_id | 기존 key/원문 hash 보존·미완성 committed mapping·수명/삭제 이력 처리 |
| pointer | 후속 migration의 legacy UUID Revision 참조 | 신규 Snowflake 결정만으로 cast/reissue 금지, PublicationStore와 일반 Update 분리 |
| 삭제 control | V13 checkpoints/worksets/object/session/runtime/dispatch/revision tasks | 계획·부재 증거·암호화 locator/lease/parent provenance 보존, Root purge와 독립 수명 |
| remediation | V14 lease/policy/remediation_of·원본/remediation partial unique | source 이후 전체 migration 확인, 실패 terminal/새 remediation 규칙 보존 |
| count | V17 counts/snapshot provenance | legacy partial=unknown 범위, 실제 Analysis/Reprocessing inventory 추가 |
| allocator | Go 격리 fixture/ADR-0002의 node high-water | 실제 schema authority·seed·registry·backup/restore·부하 검증 전 연결 금지 |

V1에는 Member DDL도 포함돼 있다. Trading Review 이관이라는 이유로 파일 전체를 Go migration으로 복사하지 않는다.
Member/Strategy/Backtest와 Compute 소유 테이블은 그대로 두며 같은 DB의 다른 기능을 복구/삭제 대상으로 삼지 않는다.
모듈별 migration 파일 소유권과 서비스 전체 실행 순서는 별개다.

## Migration authority와 중단 인계

기존 history 보존 단일 authority와 Go 전용 history+검증 baseline을 비교한다. 아직 도구/방식을 채택하지 않았다.
실제 Flyway version/script/checksum/success·catalog를 대조하고 filename-only integration 장부나 source SHA를
Flyway checksum으로 간주하지 않는다. 미기록 V1 재생·자동 baseline/repair/history 삭제를 하지 않는다.
새 DB bootstrap과 기존 DB upgrade를 각각 검증하며 새 migration 번호는 전체 namespace를 확인한 뒤 정한다.

| 단계 | 필요한 완료 증거 |
|---|---|
| 사전 read-only 조사 | 실제 target DB/schema/search_path·권한·history·전체 catalog와 기존 id/version/nullable·control inventory |
| 중단 준비 | Core Trading Review admission/Worker 중단 확인, Member/Core proxy 역할 구분, 복구 계획 |
| 실행 분류 | 기존 Run/attempt/lease/ACK·UNKNOWN 제출·terminal TTL·삭제 checkpoint를 완료/재개/명시 종료로 분류 |
| 적용 리허설 | integration 전용 복제 fixture에서 authority/baseline·DDL 순서·ID seed/권한·기존 조회/constraint 검증 |
| Go 인계 | 실제 command/Guard·같은 Tx·삭제/ACK·소유권·장애 복구 증거, 공개 인증/내부 wire gate 충족 |
| Core 경유 | 인증/중계만 연결, legacy Trading Review 쓰기/Worker 비활성화 유지 |
| 실패 복구 | Go 신규 쓰기 전/후를 구분. 새 schema/state를 Core가 읽을 수 있다는 증거 없이 예전 Worker 재시작 금지 |

dual-write protocol은 요구하지 않는다. 중단 배포라도 durable 작업·Compute TTL·outbox가 사라지는 것은 아니다.
공유 DB 전체 restore를 Go 단독 rollback으로 수행하지 않는다. 다른 서비스의 새 데이터를 되돌릴 수 있어
검증된 table/object 복구·forward fix·소유 서비스가 합의한 전체 복구를 구분한다. tombstone/멱등/ACK 상태는 보존한다.

## 후속 수용/검증 행렬

아래 로컬 검증 항목은 **미실행 계획**이며 새 context Scenario ID를 채택한 것이 아니다.
기존 Scenario의 원래 뜻을 유지하고 생성/Tx/경합 기술 사례는 별도 검증으로 기록한다.

| 로컬 항목 | 필요한 검증/기대 | 정본/기술 근거 |
|---|---|---|
| 저장-01 | Insert 신규 조건·Restore ID/상태/nullable 보존, invalid persisted state를 입력 성공으로 보정하지 않음 | Domain 카드·23/24/25번 |
| 저장-02 | 실제 변경 version +1·CAS/overflow, no-op은 Guard 확인 후 무변경, 일반 저장이 pointer 덮지 않음 | 23번·immutable publication |
| 저장-03 | Account/Book owner·venue/parent 일치, foreign/absent 숨김, 삭제 후 신규 접근/접수 차단 | TR-I01/02/15, TR-ACC-AUTH-002 |
| 저장-04 | 같은 owner/op/key 동시 요청 1개 resource/mapping, 다른 payload/parent conflict·namespace 격리 | public 멱등성, 추가 기술 사례 |
| 저장-05 | Tx 누락/중첩/종료/foreign scope 거절, Record 성공 뒤 Analysis 실패 전체 rollback | ADR-0001·기존 기술 증거+실제 업무 SQL |
| 저장-06 | 삭제 선행→신규 생성/발행 차단, 생성/발행 선행→요청 시점 inventory 포함 | TR-ACC-DELETE-006/007/013 |
| 저장-07 | count 중 create/purge 경합·DB 오류, count와 target 고정/전부 rollback | TR-I14/19/24·scope fence |
| 저장-08 | Root purge 뒤 replay/status 성공, 새 claim/gen 없음, mutating control은 올바른 provenance/lease 필요 | TR-ACC-DELETE-011·새 제어 기술 사례 |
| 저장-09 | original FAILED 유지·remediation 새 identity·진행 child/parent overlap, 완료 증거/차단 보존 | lifecycle·V14·TR-ACC-DELETE-012 |
| 저장-10 | raw-only는 Ledger/Analysis 보존, 전체 Book 삭제만 subtree purge | TR-ACC-DELETE-003/006 |
| 저장-11 | metadata .499/.500·second/day carry·범위/DB 왕복·최초/replay precision, 원본 hash 시각 그대로 | Core helper·25번 |
| 저장-12 | Snowflake 사전 발급·중첩 거절·동시/재시작·legacy seed/복구, unused ID 재사용 없음 | ADR-0002·별도 운영 리허설 |
| 저장-13 | commit 응답 유실·이전 Tx 늦은 commit, SELECT miss로 rollback 오인 없음, 같은 key fence 복구 | ADR-0001·UNKNOWN |
| 저장-14 | 실제 history/catalog·기존 ID/FK·control/ACK·old/new schema·소유권 유지·rollback 범위 | 인계 계획·integration 전용 리허설 |

새 SQL이 생기면 필요한 format/vet/unit/import 검증과 실제 PostgreSQL 경합/장애 검증을 실행한다.
현재 문서 작업은 새 테스트를 만들거나 과거 fixture 성공을 위 표의 실행 증거로 주장하지 않는다.
Go 포함 E2E 전 integration 계약 동기화 검사가 필수이며 production 데이터 DB를 테스트 초기화 대상으로 쓰지 않는다.

## 최초 저장 설계 문서/snapshot 검증 이력

이전 context PR #50과 Go PR #24는 merge됐다. 조사 시 Core main에는 새 API DRAFT가 없고 서비스 경계가
불일치해 verify-context-doc-sync.ps1이 실패했다. 오래된 자동화 PR #122는 Context c7a051d76b95를 가리킨다.
이 작업에서 [Core snapshot PR](https://github.com/refinvest-dev/core-api/pull/124)을 별도로 준비해 문서 2개와 revision 표식만 동기화한다.
작업 branch의 문서/계약 검사는 기존 main 동기화 완료나 사람이 PR을 merge했다는 증거가 아니다.
기존 #122와 중복 merge하지 않도록 Context revision을 확인한다.

이번 실행은 Markdown 상대 링크/fence/공백·변경 범위와 source 대조, snapshot의 기계적 복사/검사다.
새 업무 코드·DDL·실제 target DB audit·부하/복구·새 SQL/HTTP/E2E는 수행하지 않는다.

## 설계 패키지의 남은 결정

| 우선순위 | 결정/증적 | 위치 |
|---|---|---|
| 1 제품/wire | archive 조회/삭제·Book 응답·operation 오류·인증/authority와 내부 profile·삭제 status control query | context API DRAFT/ADR 리뷰 |
| 2 저장 정합성 | 최종 writer/lock graph·scope overlap·purge 뒤 mutation fence/provenance·멱등 UNKNOWN 복구 | 이 저장 설계와 실제 SQL 검증 |
| 3 값/ID | metadata 반올림·catalog/Unicode 호환성·Snowflake 발급 방식/registry/seed·SLO | Domain/저장/ID ADR·리허설 |
| 4 인계 | authority/baseline·기존 작업/keys·backup/rollback·Core 비활성화 | DB 인계 계획·실제 환경 증거 |

Account/Book의 Domain→Use Case→API→저장 설계 검토안은 작성 단계까지 연결했다.
[잔여 결정 리뷰](../account-book-decisions.md)에서 위 결정의 구체 우선안·대안·채택/증적 상태를 정리했다.
다음은 그 리뷰를 제품 정본/ADR·schema 초안·example에 반영할 범위를 정하는 계약 검토다. 이 패키지 작성/PR merge만으로 구현에
전환하지 않는다. 다른 Import/Normalization/Analysis Domain 설계 완료도 뜻하지 않는다.

## T01~T03 수용 계획 보완

[T01-L01~L08](transactions.md#실제-검증을-위한-t01-수용-계획)과
[T02-C01~C05/T03-O01~O05](control-and-overlap.md#t02t03-수용-계획)는 위 저장-04~10/13의 구체 후속이다.
모두 새 **미실행** 계획이다. actual PostgreSQL은 별도 connection·실제 lock 대기와 제어 barrier로 검사하고,
새 carrier·legacy 관계·late Compute identity의 정리 범위를 구현하지 않은 과거 표본으로 대신 증명하지 않는다.
같은 Account shared carrier의 초기화/retirement·부하와 실제 고정 target/locator 보존까지 확인해야 한다.
source 리뷰·Markdown CI는 대상 DB audit/접수·purge 경합·복구 리허설이 아니다.

## T04/T05 후속 인계 증거

[ID·값 상세](identity-and-values.md)와 [측정 기록](../../../engineering/ACCOUNT_BOOK_MODEL_VERIFICATION.md#t04t05-값-표현의-로컬-비교-증거)을 함께 읽는다.
표준 라이브러리 비교·기존 allocator 순수 테스트 3개는 실제 target DB/driver/HTTP 검증이 아니다.

- authority registry에 Core의 다른 ID 발급·Go API/Worker·DB/schema/search_path·node를 포함한다. Trading Review Core 중단과 다른 Core generator 중단을 혼동하지 않는다.
- 현재 allocator는 없는 node row를 자동 생성한다. 검증된 신규 namespace 초기화와 legacy/reserved state 복구를 분리해야 하며, missing-row fail-closed가 이미 구현됐다고 하지 않는다.
- live MAX(id)만으로 seed를 정하지 않는다. node별 durable high-water·사용하지 않은 발급·backup/WAL/원 writer/clone 활성화 fence를 함께 확인한다. 기존 ID/FK는 재발급하지 않는다.
- 실제 timestamp column precision/range·JDBC/pgx 왕복·최초/replay 응답을 확인한다. 로컬 8개 반올림 비교와 parent precision 반례는 DB 증거가 아니다.
- 이름의 UTF-16/rune 경계·NUL·최초 Core/내부 Go strict Unicode parse를 검증한다. decode 뒤 UTF-8 검사만으로 손상 입력을 거절했다고 하지 않는다.
- 실제 legacy timezone inventory와 projection/Restore/새 계산의 경로, Compute deployment tzdb/DST 규칙을 확인한다. 로컬 이름 집합 일치는 계산 규칙 호환성을 증명하지 않는다.

제품 8개·기술 12개 계획은 미실행이다. 다음 E01/E02는 read-only history/catalog·기존 ID/작업·권한·backup/복구·Core 비활성화/인계 증거의 확인 범위를 구체화한다.
문서 merge/CI는 운영 gate 통과·정책 채택·업무 구현 전환이 아니다.

## E01/E02 로컬 관측 이후

[환경별 상세](environment-handover.md)와 [관측 기록](../../../engineering/ENVIRONMENT_HANDOVER_REVIEW.md)에서
Core 설정 후보의 TR table 부재와 integration의 V1~V10/삭제 table 8개 부재·Compute 소유 table 17개를 구분했다.
이번 read-only 조사를 과거 작성 당시의 미실행 문구와 구분한다. 실제 target 지정·authority/baseline 채택·운영 인계는 남아 있다.
ACK terminal failure 3건·Core retention/deletion 기본 활성과 spool 작업도 확인했다. 새 기술 계획 10개는 미실행이며,
다음은 대상 정보와 정책 채택/잔여 계약·운영 증거를 확보하는 단계다. Store/HTTP 구현이나 DDL 적용은 시작하지 않았다.
