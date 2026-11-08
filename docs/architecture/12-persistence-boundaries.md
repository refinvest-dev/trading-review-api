# Aggregate·저장 책임·원자성 경계

상태: source 조사와 실제 조회/Tx 구현에 근거한 저장 설계. Tx-bound 전달은 ADR-0001로 선택했다.
아직 없는 쓰기 Aggregate·SQL/constraint·DB 인계는 해당 구현/검증 gate에서 확정한다.
근거는 [Core inventory](../../engineering/CORE_PERSISTENCE_INVENTORY.md)와 context의
TRADING_REVIEW_PERSISTENCE/DOMAIN/ADR-072다. 테이블 수와 Aggregate 수를 일치시키지 않는다.

## 모델과 저장 단위

| 소유자 | 모델/경계 | Store 책임 | 함께 묶을 수 있는 저장 |
|---|---|---|---|
| Record | Account | owner·venue·status·generation·version 검증 | 생성/삭제 요청 시 control 기록 |
| Record | Book | parent ownership·mode·latest pointers·version | 발행 시 pointer CAS |
| Record | ImportSession + Artifact + NormalizationRun | Session lifecycle을 거치는 입력·실행 변경 | admission의 Run/Dispatch/idempotency |
| Record | LedgerRevision + membership/manifest/evidence projection/supplement | 불변 결과와 출처 보존 | publication 전체 |
| Analysis | AnalysisRun + completed Result | Revision/version/config/generation 고정·전이 | Run/Result/dispatch/ACK 및 Record pointer |
| Record | DeletionRequest/ReprocessingRun | scope·세대·계획·checkpoint·완료 | Workflow가 두 모듈을 같은 Tx에 참여 |

NormalizationRun의 별도 row CAS는 Session 소속 규칙을 우회하지 않는다. Metric/Finding/Evidence는
독립 갱신용 Repository를 기본 생성하지 않고 Result의 검증된 투영으로 저장한다. 세부 VO/Entity는
context 의미를 따르며 별도 ID가 있다는 이유만으로 Aggregate로 승격하지 않는다.
Record canonical content와 membership·snapshot의 공유/보존 관계는 기존 FK/출처 의미를 유지한다.

## 작은 persistence capability

- Aggregate Store: **변경용** command-side 복원/저장. LoadByID의 SELECT도 포함하며 Insert/Update·expected version을 구분한다.
- Reader: **조회용** 상세/목록/검색 projection. owner·공개 상태·Guard를 반영하며 Store의 변경 근거를 대체하지 않는다.
- AdmissionStore: Run+dispatch+멱등성의 원자적 접수. 외부 Compute create는 이후.
- StagingStore: 검증된 transport/section·bounded batch·private scope/checkpoint. public pointer 변경 금지.
- PublicationStore: 자기 모듈의 확정 결과·실행 상태·outbox 변경. 상대 table 직접 쓰기 금지.
- ScopeInventory/DeletionStore: 요청 시점 count·target/checkpoint와 tombstone 저장.

이 이름들은 책임 구분이며 소비자 없는 인터페이스 생성을 지시하지 않는다. 물리 JSONB 저장을
그대로 HTTP DTO나 domain struct에 묶지 않는다. ID·NULL·decimal/time precision을 명시 변환한다.
모든 저장은 영향받은 row 수/unique conflict를 검사한다. ON CONFLICT DO NOTHING은 무조건 성공이
아니며 existing content/owner/pin이 같은지 확인한다.

## Reader/Store 계약과 명명

[23번](23-reader-store-contracts.md)이 조회용/변경용 분리·GetByID/LoadByID/List·부재 의미·
Insert/Update/CAS·대량 저장·여러 row의 Aggregate 저장 단위를 정의한다. SQL 종류보다 목적을 기준으로
나누고, 같은 DB/pool을 유지한다. Reader로 DTO를 가져와 command Aggregate를 무검증 재구성하지 않는다.

## 주요 쓰기 경로

| 경로 | Tx 안의 변화 | Tx 밖/복구 | 실패 시 공개 상태 |
|---|---|---|---|
| 일반 admission | owner/Guard·unique 확인, Run+Dispatch+key | submit/poll, unknown create 재조회 | 신규 결과 없음 |
| upload | role/key/metadata 등록 전후 짧은 예약/확정 | 암호화 Object write·검증, 미완료 cleanup | UPLOADED 부분 성공 금지 |
| Normalization publication | Guard/attempt/pin 재검증, Revision/근거/Session/Book/Run/ACK | 수신/검증 먼저, ACK 이후 | 전부 rollback |
| Analysis publication | Guard/Run 검증, Result/COMPLETED/Record pointer/ACK | compute/input/result I/O, ACK | 기존 result/pointer 유지 |
| 삭제 접수 | scope 잠금·count/checklist·generation/tombstone/request·Analysis 차단 | 취소·purge·실제 부재 확인 | 차단과 request 함께 rollback |
| 재처리 공개 | 요청 child/lineage/pointers/완료·해당 ACK decision | 요청 단계 준비·검증/cleanup | 기존 공개 상태 유지, 복합 요청은 R1/A1 유지 |
| ACK dispatcher | lease claim·성공/실패 기록 | 동일 ACK 전송 | 결과 재발행 금지 |

publication 전에 외부 I/O와 무거운 hash 검증을 끝낸다. 그러나 이전 검증만으로 stale 데이터를
발행하지 않고 같은 Tx에서 현재 identity/pin/checkpoint/Guard를 다시 대조한다.
Book latestAnalysis 정책은 현재 물리 구현에 없으므로 latest completed/현재 Revision 등 순서를
추측하지 않는다. context 의미 확정 후 CAS precondition과 과거 Revision 분석 완료 처리까지 검증한다.

## 신규 Analysis/Reprocessing 저장

기존 migration에 영속 runtime이 없으므로 새 table/index/checkpoint가 필요하다. 정확한 DDL은
Go migration baseline 결정 이후 생성한다. 다음 constraint를 설계 입력으로 삼는다.

- owner/Book/Revision 연결과 불변 version/config/input/result pair.
- logical key별 active attempt·성공 uniqueness, concurrent admission 충돌 처리.
- prepared 결과와 published 결과의 접근 분리, completed Result 없는 완료 금지.
- Record의 Book pointer 갱신이 Analysis 결과와 같은 실제 Tx에 참여.
- 모듈별 outbox/멱등성 namespace와 실제 resource_id 표현 검토.
- purge와 count snapshot에 새 모델을 포함하며 기존 LEGACY_PARTIAL을 소급 변경하지 않음.

scope 접근·hash·상태 계약을 바꿀 필요가 생기면 context를 먼저 변경한다.

## 대용량과 기존 Aggregate 경로

Store의 Aggregate 복원은 Book의 전체 ledger 또는 Result의 전체 evidence를 메모리에 로딩한다는
의미가 아니다. command에 필요한 상태와 불변 descriptor만 복원하고 큰 데이터는 Revision에
고정된 bounded reader/staging capability로 검증한다. streaming 검증 완료 표식은 정확한 hash/
version/attempt와 결속되어야 하며 임의 bool만으로 완전한 결과를 주장하지 않는다.

재처리 준비에는 기존 Session ACCEPTED 전이를 재실행하지 않는 전용 경로가 필요하다.
정상 validation 재시도와 immutable 재처리의 identity/허용 상태를 구분한다. 그 child Run/Session
저장 계약을 정본과 맞추기 전에는 V3 active-session constraint를 완화하지 않는다.
삭제 후 제어 outbox/checkpoint의 보존은 정상 사용자 조회 차단과 별개이며 정책에 맞게 최소화한다.
