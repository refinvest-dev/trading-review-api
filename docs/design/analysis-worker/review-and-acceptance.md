# Analysis Worker source 리뷰·수용 계획

상태: [Worker 명세](README.md)의 고정 source 조사와 **미실행 계획**이다.
문서/기술 CI·다른 SHA의 Core/Compute smoke를 새 Go Worker 실행·제품 채택·실제 인계 증거로 승계하지 않는다.

## source 대조

| ID | 실제 source/관측 | Go 명세의 처리 |
|---|---|---|
| AWR-R01 | [Core builder](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt)의 transactional export/Artifact put | durable preparation→bounded 외부 작업→BindOnce. builder 호출을 그대로 scheduler에 붙이지 않음 |
| AWR-R02 | [Compute route](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/api/routes/trading_analytics_jobs.py)·[submit](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_jobs.py)는 size/implementation/version 검사 뒤 repository 호출 | generic 503/validation 거절이 이전 create UNKNOWN의 부재 증거는 아님 |
| AWR-R03 | [repository create](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py)·[documents](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/analytics_documents.py)는 새 202의 작은 Accepted, replay 200의 current status·capacity 전 key 해소 | 두 응답 모델/identity 구분·원 key/initial token 유지·지연 관측으로 상태 초기화 금지 |
| AWR-R04 | 같은 repository update_grants는 full-body hash·최초 receipt replay를 current row 검사 전 반환, 두 mode의 failure/claim/expected CAS 분리 | durable update intent/next token·오래된 effect receipt와 current status 분리·새 key로 UNKNOWN 회피 금지 |
| AWR-R05 | [Compute worker](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_worker.py)·repository는 60s lease/20s heartbeat·leaseGeneration CAS·same-attempt reclaim | Go claim/lease와 별도. 시간 경과만으로 Compute retry attempt를 만들지 않음 |
| AWR-R06 | repository fail_attempt/status expiry는 retryable failure의 PENDING·세 attempt/cutoff·FAILED terminal을 관리 | 정상 poll/HTTP/download counter와 구분·원 cutoff/nextDue·승인 failure, Metric 상태는 정상 완료 |
| AWR-R07 | [공유 payload route](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/api/routes/trading_review_jobs.py)·[result integrity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/analytics/result_integrity.py)는 Analytics-specific descriptor/typed hash·공유 endpoint | SINGLE_RESOURCE exact bytes·bounded spool/sealed stage·원 section/hash/closure 검증. Python bytes heap 방식을 Go 수신 기본으로 삼지 않음 |
| AWR-R08 | repository acknowledge는 원 job/Run/payload/attempt/generation/result hash·receipt fingerprint와 expiresAt 검증 | commit 뒤 고정 ACK만 전송·만료 전 404/409 incident·후속 삭제로 disposition 변경 금지 |
| AWR-R09 | Analytics cancel은 terminal job을 되돌리지 않고 현재 상태를 반환할 수 있음. [실제 부재 정본](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_RUNTIME_DELETION.md)은 Normalization Run 대상 | 202/404/TTL을 absence로 간주하지 않음. Analytics create UNKNOWN 삭제 fence/자원 부재 계약은 별도 gate |
| AWR-R10 | [Go runtime](https://github.com/refinvest-dev/trading-review-api/blob/983195ee433cab5eaf681729714990a8d2fc5061/internal/bootstrap/runtime.go)·[HTTP 종료](https://github.com/refinvest-dev/trading-review-api/blob/983195ee433cab5eaf681729714990a8d2fc5061/internal/platform/httpserver/server.go)는 standby ready·drain/join/미join 자원 순서를 구현. Compute host는 bounded heartbeat join | 현재 기술 기반과 미래 Worker host를 구분·동시성/cleanup/새 binding 후속. Go HTTP/JSON 기본 동작도 독립 검증 |

관측 범위의 Core 코드는 입력 builder/reader/storage 중심이며 완성된 Analytics orchestration을 직역하는 이관으로 간주하지 않는다.
정본 state/숫자는 기존 contract이고 Go preparation/전송/cleanup 예산·authority·public CANCELLED projection은 미채택/미확정이다.

## 새 수용 계획 — 28개 모두 미실행

| ID | 시나리오 | 필요한 Then / 기존 연결 |
|---|---|---|
| AWR-A01 | queue claim 뒤 parent/Guard 거절·claim DB 실패 | commit 전 외부 실행 없음·queue→parent 역순 없음·원 단계 checkpoint; AST-A09/10 |
| AWR-A02 | pending Run source V2 proof 손상·zero-unit·원 pin 불일치 | 빈 데이터/가짜 hash로 진행하지 않음·admission 거절과 저장 손상 구분; AST-A03 |
| AWR-A03 | 느린 export/Storage·브라우저 abort·spool quota/파일 실패 | DB Tx/I/O 분리·bounded Close·durable 작업 독립; AST-A08 |
| AWR-A04 | 첫 Artifact 뒤 종료·두 pair 동시 채택·bind commit UNKNOWN | 한 binding/원 receipt·부분 입력 없음·adopted 파일 조기 purge 없음; AST-A05~07 |
| AWR-A05 | Go lease 교체 뒤 old Worker 응답/파일 완료 | 새 nonce/version CAS·다른 Worker/shared adoption 보호·새 Compute attempt 없음 |
| AWR-A06 | create 202/200의 모든 current state·locator만 변경한 replay | 정확 DTO/pins·원 token/key·상태 rollback 없음·기존 grant 유지 |
| AWR-A07 | create timeout/잘린 응답·이후 503/422·job ID 미기록·key 보관 창 종료 | 과거 UNKNOWN/권위 복구·안전 창 밖 create replay/새 key/Run 없음·이번 거절과 이전 effect 구분 |
| AWR-A08 | capacity 503/Retry-After·job 생성 전 장기 준비 | Go 전송 예산 내 원 key·Compute attempt 미소모·없는 job의 24h deadline 합성 없음 |
| AWR-A09 | 지연 status/먼저 도착한 terminal·모르는 revision/다른 source | current claim/원 pending intent로 fence·높은 revision 무조건 채택/terminal 역전 없음 |
| AWR-A10 | queued expiry와 active fetch/committed failure 경쟁 | REPLACE의 no-claim/no-failure·동일 token과 START_RETRY의 failure 조건 구분 |
| AWR-A11 | retry attempt 3/cutoff equality·삭제/Run terminal과 경합 | 원 예산/권위 내에서만 새 token/action·Run RUNNING/terminal 분리 |
| AWR-A12 | grant 응답 유실·expired body·최초 receipt 뒤 current 상태 진전 | 동일 key/body/next token 복구·effect receipt만 저장·최신 상태 rollback 없음 |
| AWR-A13 | grant 409·lease 상실·current revision 불명확 | 원 action 효과 해소 전 새 intent/key/token 없음·CAS/incident 구분 |
| AWR-A14 | 정상 poll·HTTP 실패·download 재시도·Go 재claim | 서로 다른 counter·Compute attempt inflation/실패 예산 reset 없음 |
| AWR-A15 | 재기동/clock 차이·cutoff/grant/payload expiry 경계 | 원 anchor/정확 expected cutoff·post-lock 판정·각 TTL 혼용 없음 |
| AWR-A16 | Compute FAILED vs capability/sample/0/Finding=[] | 승인 safe failure 또는 정상 completed Metric·false failure/재계산 없음 |
| AWR-A17 | unexpected CANCELLED·local FAILED 뒤 늦은 current payload | public 상태 임의 추가/매핑 없음·발행 차단·새 stale ACK 사유 없음 |
| AWR-A18 | old attempt/증가한 삭제 generation descriptor | 원 job/Run/stale proof 검증 후 bounded 폐기 결정·필수 아닌 bytes 다운로드 없음 |
| AWR-A19 | gzip/자동 해제·media/size/SHA·duplicate/case/null/EOF 오류 | 정확 entity bytes·strict parser·cap 초과/부분 성공/PERSISTED 없음 |
| AWR-A20 | payload stream 중단·만료 전 재시도·다른 descriptor/Range | 같은 identity 전체 재요청·독립 download counter·wire 확장/교체 없음 |
| AWR-A21 | stage seal 뒤 교체·6section/Metric/hash/source closure 누락 | exact incarnation verification·원 값 보존·일부 검사로 전체 통과 없음; AST-A11/12 |
| AWR-A22 | 일반 publication 부분 실패·중복 결과·commit UNKNOWN | 결과/Run/pointer/ACK 전체 원자성·원 receipt 복구·중복 발행 없음; AST-A13/14 |
| AWR-A23 | private A2 검증 뒤 취소/TTL·R2 성공 뒤 A2/최종 Tx 실패 | private 유지·known-abort R1/A1·원 pair UNKNOWN 복구·prepare≠ACK; AST-A15 |
| AWR-A24 | ACK 유실/성공 직후 종료·expiry 전후 404/410/409 | 고정 ACK만 재전송·정확 incident/expiry 종료·결과 재발행 없음; AST-A21 |
| AWR-A25 | cancel 202에 COMPLETED·job ID 없는 create UNKNOWN 중 삭제 | 취소/absence 오인 없음·실제 Analytics remote fence/proof 없으면 전체 완료 아님 |
| AWR-A26 | Raw-only·root purge 뒤 재시작·shared 파일/remote 부재 미확인 | retained 결과 보존·정당 control·component 실제 proof·기존 generation 혼용 없음 |
| AWR-A27 | drain 중 DB/HTTP/heartbeat 지연·join 실패·재기동 | 새 claim 중단·유한 cleanup/Close/join·pool 조기 종료 없음·원 intent/nonce 재개 |
| AWR-A28 | Transport 자동 replay/redirect·safe log/metric/trace | 같은 key/frozen bytes·operation budget·business attempt 분리·credential/원문/PII 누출 없음 |

계획 ID는 canonical TR-ACC·기존 AND/AUC/AST/AR를 대체하지 않는다. 수용 구현 시 적용되는 기존 Scenario ID/Then과 실제 fixture·증거를 함께 연결한다.

## 검증 범위와 다음 단계

이번 작업은 source/정본/이전 설계 대조와 Markdown 링크/형식 검사다. 28개 계획·업무 SQL/HTTP/Storage·
lease 경합/메모리/부하/장애·실제 Worker 종료·Analytics runtime 부재 계약·새 Go E2E는 미실행이다.
private 최종 판단/ACK 창·unexpected CANCELLED·pre-job 예산·Worker authority/쓰기 선형화는 별도 Context/운영 gate다.
수용 전 새 public enum·disposition·Analytics deletion route·hard deadline을 활성화하지 않는다.

[Analysis 저장 Port/SQL 상세 계약](../analysis-persistence/README.md)에 AW01~11의 소비자 메서드·typed receipt/error·
조건부 저장·원 logical/source key·FK/unique lock graph·row/index·create/update/ACK control과 mixed ID/legacy 검토를 연결했다.
source 8건·새 APC-A01~16은 미실행이며 다음은 Analysis 통합 판정이다.
새 stage가 필요하다는 이유로 빈 패키지/범용 repository나 운영 DDL을 먼저 만들지 않는다. 명시 업무 구현 전환은 별도다.
