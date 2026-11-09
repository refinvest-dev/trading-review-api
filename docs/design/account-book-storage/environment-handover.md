# E01/E02: 환경 구분과 중단 인계

상태: **로컬 읽기 전용 조사 완료·실제 인계 대상/운영 증거 미확정**.
[이번 관측](../../../engineering/ENVIRONMENT_HANDOVER_REVIEW.md)과
[기계 판독 증거](../../../engineering/environment-handover-evidence.json)는 source/로컬 DB snapshot이며 인계 승인서가 아니다.
제품 소유권은 Context ADR-072, ID/값의 후속 조건은 [T04/T05](identity-and-values.md)를 따른다.

## E01: 먼저 대상과 이력을 구분

Core .env 후보 DB에는 전체 schema에서 trading_* table이 없었다. public에는 members가 관측됐지만
그 사실은 DB 전체가 비어 있다는 뜻이 아니다. integration public에는 Core legacy 24개와 Compute 17개가
섞여 있었다. integration을 사용자 데이터 인계 대상으로 대체하거나 다른 test schema의 Flyway history를
public에 적용한 이력으로 취급하지 않는다. 최종 대상 DB/schema·설정 유래·관측 시점은 별도 확정한다.

| 대상 상태 | 후속 경로 | 금지할 판단 |
|---|---|---|
| Trading Review 미설치인 기존 공유 DB | 기존 Core catalog/history·Member 의존성을 먼저 검증한 TR 신규 설치 경로 | 전체 DB 빈 상태 가정·Core V1~전체 migration 자동 재생 |
| 별도 기존 TR DB/schema | 그 대상에서 history/catalog·ID/키·진행 작업을 다시 관측한 upgrade/인계 경로 | 로컬 Core 후보의 부재를 legacy 데이터 0으로 확대 |
| integration fixture DB | 명시한 격리 schema에서 빈 설치/기존 upgrade 리허설 | public fixture를 실제 사용자 데이터/운영 schema와 동일시 |

현재 Core source는 전역 V1~V21이며 TR 파일은 V1~V10/V13~V17이다. 파일 번호의 범위와 업무 소유권은 다르다.
V1의 members bootstrap은 Core 소유다. Go로 V1을 통째 복사하거나 Core의 다른 migration을 Go가 소유하지 않는다.
source file SHA-256은 exact Git bytes를 식별할 뿐 Flyway checksum/적용 성공 증거가 아니다.

integration filename-only 장부에는 V1~V10만 있다. Core source의 삭제 지원 table 8개가 없고 V13~V17
관련 column/index/제약도 전체 대조가 필요하다. 미기록 파일만 재생하거나 V13 이후를 자동 apply하지 않는다.
현재 initializer는 migration SQL과 filename INSERT가 별도 commit이어서 장부/DDL 불일치 가능성도 확인해야 한다.
관측된 부재는 schema drift이며 자동 repair 권한을 뜻하지 않는다.

## E01: authority·소유권·권한

기존 history를 보존하는 단일 migration authority와 Go 전용 history+검증 baseline의 두 후보는 유지한다.
선택에는 확인된 target catalog/history, 전체 source set/순서, 기존 Core 실행 책임·새 Go 실행 책임,
Member 등 경계 FK, blank-install/upgrade 각각의 리허설과 실패 복구 증거가 필요하다. 새 번호를 MAX+1로 정하지 않는다.

| 항목 | 인계 조건 |
|---|---|
| Core→Go 업무 table | source 기반 32개 legacy TR table 후보와 실제 존재/제약을 대조. 아직 없는 Analysis/Reprocessing/공유 carrier는 별도 설계 |
| Compute table | 같은 trading_* 이름이어도 Compute migration의 job/attempt/lease/payload/receipt는 Compute 소유. Go는 HTTP 계약으로 협력 |
| Member/FK | integration에서 TR→members NO ACTION FK 4개 관측. Member 데이터/DDL·인증 권위는 Core에 유지, 회원 삭제 연계 별도 검증 |
| 실행 권한 | 이번 접속 role은 두 DB 모두 superuser. read-only Tx 관측을 최소 권한 Go runtime 테스트로 표시하지 않음 |
| ID/metadata | allocator relation 부재·legacy data 유래·node별 발급 범위/backup을 조사. fixture ID·UTC/ASCII 표본으로 실제 high-water/Unicode 호환성을 증명하지 않음 |

필요 role 설계는 schema USAGE·업무 table/sequence/function/trigger 실행에 필요한 권한과 migration operator를
구분한다. 현재 role에 가능한 INSERT/DELETE/TRUNCATE가 목표 Go 권한이라는 뜻은 아니다.
공유 DB의 Core/Compute table에 대한 Go 쓰기/DDL 권한은 제공하지 않는 방향으로 리허설한다. 아직 GRANT/REVOKE하지 않았다.

## E02: Core 중단과 이후 중계는 별도 단계

Core legacy TR과 Go의 dual-write 운영은 도입하지 않는다. 중단 구간에는 Core process를 내려 둘 수 있다.
이후 Core를 인증·중계로 재시작할 때는 legacy TR HTTP admission/내부 직접 호출·Scheduler·retention/purge/spool
작업·migration 실행이 다시 활성화되지 않는 구성이 필요하다. Core 전체 process 정지와 Core 경유를 동시에 주장하지 않는다.

| 현재 Core source 경로 | 확인한 제어 | 남은 검증 |
|---|---|---|
| dispatch/poll/result/ACK/staging cleanup | refinvest.compute.enabled=true에서 Scheduler 등록 | Core 다른 Compute 업무도 쓰는 전역 설정. TR 전용 중단 구성·직접 호출 차단·진행 중 join 확인 |
| deletion Worker | refinvest.trading-review.deletion-enabled, matchIfMissing=true | 명시 false 또는 bean 배제, 실제 배포 상태·진행 purge drain |
| retention Scheduler | refinvest.trading-review.retention-enabled, matchIfMissing=true | 명시 false 또는 bean 배제, TTL/대기 작업 인계 |
| result spool sweeper | 해당 component에 별도 ConditionalOnProperty 없음 | 모듈/bean 배제·로컬 spool 보존/정리 소유자와 종료 확인 |
| normalization transition | schema 기반 advisory gate와 paused row | normalization 특정 경로의 fence이며 Account/Book/retention/전체 Worker 중단 증거가 아님 |

현재 모든 경로를 막는 단일 TR disable switch가 있다고 가정하지 않는다. 전역 compute flag만 내려 Core의
다른 업무까지 중단시키는 방안을 확정하지도 않는다. 이 PR은 설정·bean/route·프로세스를 변경하지 않는다.

## E02: durable 작업 분류와 재개

| 관측/상태 | 다음 판정과 보존할 값 |
|---|---|
| terminal Run/Dispatch | terminal이 ACK 완료·runtime 삭제·Object 부재를 뜻하지 않음. disposition/ACK receipt와 계산 TTL을 별도 확인 |
| ACK 실패/응답 유실 | 같은 ackId/attempt/payload hash/generation/disposition과 retry 정책 보존. 새 결과/새 key로 재발행하지 않음 |
| create UNKNOWN·in-flight call | 기존 compute key/attempt identity로 실제 상태 재조회, 기존 lease/late response 확인. SELECT miss만으로 rollback 단정 금지 |
| staging/lease | 현재 snapshot의 0건만으로 다른 schema·Object/spool·새 요청·배포 writer 종료를 입증하지 않음 |
| deletion/remediation/checkpoint | Root 부재·Run terminal과 별개로 task/locator/parent provenance·FAILED 원본/새 remediation·부재 증거 보존 |
| grant/DEK/Object | 저장 유래 locator/키 버전·기발급 URL/TTL·회수/삭제 범위와 접근 주체 확인. DB read-only 조사로 접근/삭제 완료를 선언하지 않음 |

이번 integration에는 Run/Dispatch terminal 외에 ACK TERMINAL_FAILURE 3건이 남았다. 이를 자동 retry·새 Run으로
바꾸거나 fixture 실패를 지우지 않았다. 현재 수치는 운영 backlog가 아니며 실제 TTL/외부 부재를 확인하지 않았다.
배포 writer 중단과 in-flight drain 증거를 확보한 뒤 확정한 대상에서 다시 inventory한다.

## 인계와 복구의 순서

1. 대상·migration authority·소유권/권한·키/Object·복구 범위와 수용 기준을 확정한다.
2. 격리 integration schema에서 신규 설치와 실제 이력 기반 upgrade를 각각 리허설한다. 공유 public fixture/사용자 DB를 reset하지 않는다.
3. Core legacy 접수와 모든 TR writer를 중단하고 in-flight drain·lease/UNKNOWN/ACK/TTL inventory를 고정한다.
4. 승인한 DDL/baseline/ID seed·role 변경을 배포 절차로 적용한다. 이번 문서 PR에서 실행하지 않는다.
5. Go의 기존/신규 조회·소유권·원자성·재시작/ACK/삭제/인증 gate를 검증한 뒤 Core 인증·중계로 전환한다.
6. Go 쓰기 전 실패는 이전 경로 복구 조건을 대조한다. Go 쓰기 후는 새 schema/state에 대한 Core 호환성 증거 없이 기존 Worker를 재시작하지 않는다.

공유 DB 전체 restore는 다른 소유 서비스 데이터까지 되돌릴 수 있다. table/object 단위 복구·forward fix·
전체 서비스가 합의한 restore를 구분하고 tombstone/멱등/ACK·외부 발급 ID를 보존한다. backup 존재와 restore 성공도 다르다.

## 미실행 수용 계획

다음 10개는 새 **미실행 기술 계획**이다. read-only snapshot 관측과 구분하며 정본 Scenario ID를 대체하지 않는다.

| ID | 조건 | 기대 assertion |
|---|---|---|
| E01-01 | 확정 target·schema·history/장부 누락·checksum/catalog drift | target 구분·원본 history 보존·자동 baseline/repair/재생 없음 |
| E01-02 | 빈 TR 설치와 기존 TR upgrade·전역 migration 순서 | 양 경로 독립 재현·Core/Compute 소유권 유지·중복 적용/번호 충돌 없음 |
| E01-03 | runtime/operator role·FK/trigger/function | 최소 권한 실제 검증·Member/Compute 쓰기/DDL 불가·읽기 projection 권한과 생성 권한 구분 |
| E01-04 | legacy ID/UUID·node/high-water·복구/clone | 기존 참조·사용하지 않은 발급 상한 보존·missing state silent reset 없음 |
| E01-05 | 실제 legacy metadata·Unicode/zone·driver 왕복 | 승인 표현/응답·원문 hash 보존, ASCII/UTC fixture로 일반화 없음 |
| E02-01 | Core 중단·중계 재시작·직접 호출/모든 TR scheduler | 새 접수/발급/삭제·retention 재개 없음, Core 다른 업무 영향 명시 |
| E02-02 | 진행 create UNKNOWN·늦은 응답·lease/clock | 같은 compute key/attempt로 복구·새 제출 중복 없음·영속 deadline 유지 |
| E02-03 | terminal Run + ACK 실패/응답 유실/TTL | 같은 ACK identity/disposition 재전송·결과 재발행 없음·외부 실제 부재 별도 확인 |
| E02-04 | 삭제 overlap/remediation·Object/DEK·checkpoint | Guard/locator/근거 보존·실제 삭제 증거 전 완료 선언 없음 |
| E02-05 | Go 쓰기 전/후 장애·공유 DB restore | 검증된 복구 경로·다른 소유 데이터 보존·이전 Worker 무검증 재시작 없음 |

다음은 target 확인과 수용 정책 채택/잔여 계약 리뷰다. 일반 다음 요청은 미확정 대상의 migration 적용이나
새 Store/Use Case/HTTP 구현 전환을 뜻하지 않는다. 확인 가능한 read-only 조사는 진행하고 대상 정보만으로 구현 승인을 추정하지 않는다.
