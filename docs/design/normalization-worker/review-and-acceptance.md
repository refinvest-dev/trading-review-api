# Normalization Worker source 차이와 수용 계획

상태: [실행 명세 후보](README.md). 관측·권장안과 **미실행** 수용 계획을 구분한다.
기존 Core/Compute 테스트나 main smoke 성공을 새 Go Worker의 검증으로 표시하지 않는다.

## source 리뷰

| ID | source 관측 | Go 설계·후속 검증 |
|---|---|---|
| NWR-R01 | Core create_started_at이 재claim을 막고 timeout은 CREATE_OUTCOME_UNKNOWN hold | 원 create 요청/identity 재현·별도 reconcile/owner/기한·Run 삭제 경로. lease 만료로 자동 새 key 금지 |
| NWR-R02 | Poll이 grantUpdateKey를 매 호출 생성하고 status로 수렴, 정본은 key/body durable 기록 요구 | expected/next token·revision·두 grant/key를 send 전 고정, crash/exact replay/409 경쟁 검증 |
| NWR-R03 | claim nonce·Run currentAttempt·dispatch attempt_count·poll_failure_count·result_attempt_count·ACK count가 별개 | Go 이름/증가/reset·pin/clock을 분리. 성공 poll·재시작으로 업무 예산 연장하지 않음 |
| NWR-R04 | submit/poll/result의 elapsed 비교 경계가 다르고 PENDING 정상 poll은 별도 경로 | 실제 정책·equality 대조. grant deadline·lease·장기 retry budget·미채택 hard deadline 구분 |
| NWR-R05 | Core dispatch/poll/ACK lease 45초·result 15분·HTTP 20초·poll 5초 관측 | Go 숫자 자동 채택 금지. bounded 작업/갱신·lease loss·fencing을 실측 |
| NWR-R06 | Processor가 processOne 내부에서 최대 두 번 download, 완전 local stage 재사용 | hash 재조회 allowance의 crash 경계·exact checkpoint/format·expiry 뒤 재검증·부분 stage 차단 |
| NWR-R07 | ReadyLease row lock과 batch 저장·UTF-16 sort key·별도 독립 verifier | 같은 Tx stage fencing·bounded parser/iterator·duplicate key/precision·검증 후 stage 변경 방지 |
| NWR-R08 | publication transition pause·DB bulk copy·ACK enqueue 원자 처리 | partial DML/UNKNOWN·짧은 Tx 목표를 실제 SQL/부하로 검증. pause/send drain까지 확인 |
| NWR-R09 | ACK 전용 claim/counter·payload expiry와 ACK retry deadline·전송 후 CAS | full binding·at-least-once·별도 failure/운영 복구. ACK 오류가 publication 반복으로 연결되지 않음 |
| NWR-R10 | grant consume commit 뒤 stream open·legacy encrypted spool 나이 정리·Compute process 부재 추적 | single-read 실패·active workspace/child/parent 종료·late write·원격/legacy 부재 proof 분리 |

source 관측은 기존 구현 전체의 결함 판정이 아니다. Core Caller/adapter/transition·Compute repository의 원자 경로와
운영 remediation을 함께 검증한다. 새 Go 권장안도 제품/wire 정책을 독자 변경하는 근거가 아니다.

## 미실행 수용 계획

NWR-A는 로컬 설계 ID다. canonical TR-ACC·IMP-D/IUC-A/IST-A·Context HTTP/제품 계획을 대체하지 않는다.
실제 integration DB/Storage·fault injection·두 Worker 경합 fixture는 구현 범위 확정 뒤 추가한다.

| ID | 조건/실행 | 기대 결과 |
|---|---|---|
| NWR-A01 | 두 Worker claim·재선점·같은 process 이름의 오래된 claim | 현재 nonce/version·expiry만 저장 권한, 중복 접수/발행 없음 |
| NWR-A02 | queue claim과 parent-first 삭제/발행 역대기 | claim commit 후 scope 검증·합의 graph, deadlock/우회 없음 |
| NWR-A03 | grant 준비 전/후 삭제·hash/type/role/TTL equality 변화 | 최종 eligibility 재검증·발급/redemption/발행 차단, source pin 불변 |
| NWR-A04 | grant consume commit 뒤 stream 실패/부분 read | single-read 재사용 금지, 승인 action·새 revision/attempt로 복구 |
| NWR-A05 | create 성공 응답 유실/송신 전후 crash·lease loss | 원 key/최초 token/body replay·같은 job, UNKNOWN 영속·새 key 회피 없음 |
| NWR-A06 | capacity 명확 미접수와 일반 429/503·Retry-After 초과 | outcome 분류·동일 identity bounded schedule, 불명확 결과 정상 retry로 축약 금지 |
| NWR-A07 | UNKNOWN에서 jobId 없이 raw/Session 삭제·늦은 create | 원 Run tombstone·재생성 차단·실제 runtime 부재 확인 |
| NWR-A08 | status의 job/logical Run·input/exact versions/result pair/token 불일치 | RESULT_READY/발행 금지, safe failure·현재 상태 보호 |
| NWR-A09 | queued grant 교체와 Compute 내부 retry action | 같은 job·action별 유지/새 token·두 role 원자 교체 |
| NWR-A10 | grant update commit/응답 유실·process 재기동·늦은 receipt | 원 update key/body와 최초 receipt·CAS 수렴, 새 revision rollback 없음 |
| NWR-A11 | grant wait deadline equality·중복 poll/update·live Compute lease | 기한 연장/부적절 update 없음·정당한 terminal/대기 |
| NWR-A12 | poll 성공/실패·terminal job retry·명시 Retry 경쟁 | 독립 counter·pin·lineage·허용 active job/Run 하나, terminal 부활 없음 |
| NWR-A13 | 큰 retry count·overflow·jitter/Retry-After·파손 legacy policy | bounded arithmetic/남은 budget·안전 오류, current/default 복구 금지 |
| NWR-A14 | 입력 거부·운영/무결성 실패·Session CAS 실패 | 올바른 REJECTED/PROCESSING_FAILED와 전체 rollback·Revision 없음 |
| NWR-A15 | descriptor/header/actual 길이·encoding·hash·중도 network abort | 원 bytes 독립 검증·hash 전 parse/stage 없음·정확 failure 분류 |
| NWR-A16 | 첫 transport hash mismatch 뒤 재조회/claim/crash 반복 | 동일 payload 한 번 allowance·영속 복구로 무한 재조회 없음 |
| NWR-A17 | 최대 정상 payload·depth/token/item/quota·동시 수신 | bounded heap/disk/동시성·계약 범위 처리, local 부족을 payload 초과로 위장 금지 |
| NWR-A18 | duplicate JSON key/item·Decimal/큰 ID·UTF-16 특수 문자 | strict 의미/정본 hash·안전 거절, float64/일반 sort 대체 없음 |
| NWR-A19 | 각 batch 전후 lease loss·stale Worker cleanup·stage 변경 | 같은 Tx fencing·새 owner 데이터 보호·잘못된 verified checkpoint 없음 |
| NWR-A20 | 완전/부분/구 stage format·payload expiry 뒤 재시작 | exact complete stage만 독립 재검증, 누락 추정·scope 우회 없음 |
| NWR-A21 | publication 단계별 장애·삭제/재처리·duplicate/다른 hash | Revision/Session/Run/pointer/ACK 전체 원자성·R2/A2 분리 공개 없음 |
| NWR-A22 | publication commit UNKNOWN/직후 crash·DB 조회 지연 | 원 logical key/fence 복구, duplicate revision/ACK identity 재생성 없음 |
| NWR-A23 | ACK 전송 실패·외부 성공 직후 crash·같은 key 다른 binding | 결과 재발행 없이 동일 ACK 재전송·conflict·claim CAS |
| NWR-A24 | ACK deadline/payload expiry·삭제와 outbox cleanup | 미전송 성공 위장 없음·복구 정보/제어 checkpoint 보존 |
| NWR-A25 | runtime 삭제 PENDING/ABSENT·stale identity·remote child/parent 잔존 | 정상 대기/오류 counter 구분·full identity/CAS·부재 proof 없이 완료 금지 |
| NWR-A26 | active spool/copy와 sweeper·late write·orphan/UNKNOWN 경쟁 | 채택/활성 자원 보호·제한 orphan 복구·실제 purge/정리 재개 |
| NWR-A27 | submit/stream/stage/publication/ACK 중 signal·drain/join 실패 | 신규 claim 중단·원 intent/checkpoint 보존·join 후 pool 종료·UNKNOWN 복구 |
| NWR-A28 | restart/cutover와 로그/trace/metric·Core 재기동 | 단일 TR writer·이력/기한 불변·민감값/고카디널리티 유출 없음 |

## 다음 상세화

실제 Port method/receipt·각 CAS predicate·counter/시각 필드와 전체 writer/lock·unique fence/Index/query plan을 연결한다.
원 create/update 재현 자료·UNKNOWN ownership/운영 복구·transport allowance·resource tracking은 검토할 구현 계약이다.
authority/profile·쓰기 차단 선형화·제품 후보/오류·실제 대상/history/운영 인계는 별도 수용한다.
확정 범위/acceptance와 구현 단계 전환을 명시하기 전 Store/Worker 업무 코드를 만들지 않는다.

근거: [Dispatch](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/dispatch/DispatchTradingNormalizationService.kt)·[Poll](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/poll/PollTradingNormalizationService.kt)·[Runtime](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt)·[Result](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingNormalizationResultProcessor.kt)·[ACK](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingNormalizationAcknowledgementService.kt)·
[Transition](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationTransitionGate.kt)·[Compute repository](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_review_jobs.py)·[Compute Worker](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/normalization_worker.py)·
[Compute runtime deletion](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/normalization_deletion.py)·[정본 persistence](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md).
