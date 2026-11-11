# Analysis source 차이·미실행 수용 계획

상태: [Analysis Domain 설계 후보](README.md). source/정적 계약 관측이며 Go 업무 실행 결과가 아니다.
기존 LGR/LUC·NWR/IPC와 canonical TR-ACC 계획을 유지한다.

## source 리뷰

| ID | 관측 | Go 판단·잔여 검토 |
|---|---|---|
| AND-R01 | Core tracked TR Analysis 관련 코드는 input builder/reader/artifact store 중심이며 Run 전체 구현을 확인하지 못함 | 완성된 Kotlin Analysis Aggregate를 직역하는 이관으로 보지 않음. source 부재는 실제 DB/배포 상태 부재 증거 아님 |
| AND-R02 | builder.prepare가 @Transactional 안에서 UUID 검증·FOR SHARE reader·두 storage put 수행 | mixed ID·현재 scope lock graph·stream 수명 검토. 외부 Storage를 긴 DB Tx 안에 복사하지 않음 |
| AND-R03 | inputIdentity는 V2 보충 근거·두 artifact bytes/ref·config/version으로 생성, UUID SQL cast·Session ACCEPTED reader | Record 공개 source capability·private R2 별도 권위, V2 zero-unit/Raw-only/legacy와 artifact 준비·adoption 재설계 |
| AND-R04 | public Run 4상태·Compute 5상태/attempt retry·Metric 4상태·Eligibility 3상태 | 상태 축 분리. cancellation Run terminal/status·failure mapping은 Context 후속 조건 |
| AND-R05 | API/Persistence logical key 예시와 Compute input hash의 포함 필드/표기 차이 | exact ownerScope/VersionSet projection·source binding/동일 내용 다른 Revision·replay 수용을 UC 전 확정, 임의 hash 추가/다른 source Run 재사용 금지 |
| AND-R06 | result V1 세 typed Metric·6 section·Findings disabled·structural counts | 별도 불변 item·partial 공개 금지·population/exclusion reason/section 수 구분 |
| AND-R07 | internal typed Metric/metricHash·7 membership role·reason별 identity·direct refs vs public generic value/resultHash·4role/reference/flat item | LP05와 Metric/selection/public mapping 후속. hash 대입·생략/기본 SUPPORTING·token 합성 금지 |
| AND-R08 | result/metric/evidence JCS hashes·UTF-16 array order·logical result metadata 제외 | ordinary JSON/Go string sort로 대체 금지, 고정 oracle·actual closure/count 독립 검증 |
| AND-R09 | create는 locator 제외·update는 locator 포함 exact fingerprint, retry/queued 교체·UNKNOWN·ACK 조건 차이 | 원 request/key/attempt/grant revision/expiry 보존, Normalization protocol 무비판 복사 금지 |
| AND-R10 | public resultId/hash/completedAt 필수, private R2/A2·현재 Compute receipt TTL | immutable descriptor/최종 Tx·private capability·prepare≠ACK, ADR-073 판단 창 미채택 유지 |
| AND-R11 | 삭제 Guard/Book pointer Record 권위·Analysis는 자기 purge·Raw-only 결과 보존 | 현재 Tx/lock·source generation·실제 부재 checkpoint, public 취소와 삭제·expiry 완료 구분 |
| AND-R12 | Context #60 main 반영·Core snapshot #129 open/CI success, 새 ingress/profile·운영 인계 미완료 | 고정 source 기준 명시·최신 sync/E2E 미실행, Go docs/CI를 정책/업무 수용으로 승계하지 않음 |

AND-R01은 Core tracked `tradingreview/`의 analysis/analytics/metric/finding/evidence 이름과
public analysis operation명 직접 검색 범위의 관측이다. 전체 동적 route·다른 레포·사용자 DB를 조사한 것은 아니다.

고정 비교 source:

- [Core builder](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt),
  [reader](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt),
  [source DTO](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/analytics/AnalyticsRevisionSource.kt),
  [artifact store](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalTradingAnalyticsArtifactStore.kt).
- [Compute model](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/analytics/model.py),
  [pure Engine](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/analytics/engine.py),
  [input adapter](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_input.py),
  [job orchestration](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_jobs.py),
  [worker](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_worker.py),
  [result projection](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_result.py),
  [identity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/analytics/identity.py),
  [integrity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/analytics/result_integrity.py),
  [job persistence](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py).
- [public schema](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/openapi/core-api.yaml), [Compute schema](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/openapi/compute-api.yaml),
  [input oracle](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/fixtures/trading-analytics/input-identity-v1.json),
  [result oracle](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/fixtures/trading-analytics/result-integrity-v1.json).

## 새 미실행 수용 계획

AND-A01~18은 **미실행**이다. 새 Go Analysis 테스트·fixture가 추가/성공한 것이 아니다.
source의 existing tests·정적 checker·기술 기반 CI와 구분하며 겹치는 기존 계획은 같은 증적에 연결한다.

| ID | 조건/실행 | 기대 결과 |
|---|---|---|
| AND-A01 | New/Restore의 invalid/zero ID·다른 source/owner·누락 terminal 필드·future status | typed 구조/상태 거절, Restore corruption과 New 입력 분류·default/새 ID 없음 |
| AND-A02 | 입력 Config/pins map/slice 변경·Snapshot/getter 중첩 값 변경·receiver copy | immutable pin/깊은 copy·Root 단일 변경/CAS, public setter/alias 없음 |
| AND-A03 | period 경계·UTC precision/DST·V1 enum/minimum/unsafe integer·legacy absent config | exact config/hash·반열린 시간·명시 resolve/Restore 구분, current/default 보정 없음 |
| AND-A04 | V1/legacy·V2 zero-unit·supplement 누락/중복·allocated fee 0/null | 정확 compatibility/proof·불가 시 Run/artifact/dispatch 전 거절·0 합성 없음; LUC-A11 |
| AND-A05 | 같은 content/다른 Revision·artifact identity·key replay·version projection 차이 | 승인 logical/source binding·inputHash 보존·다른 Run 재라벨/재bind 금지 |
| AND-A06 | Compute PENDING retry failure/terminal/replay·cancellation과 publication 경합 | 상태 축 구분·현재 attempt fence·승인된 terminal mapping, 임의 public CANCELLED 없음 |
| AND-A07 | Metric unavailable/real zero·여러 exclusion reason·zero observation·Finding eligibility | 세 Metric/Findings[]·nullable/정확 값·population/section/reason count 구분 |
| AND-A08 | typed metric variant·Decimal/rational·signed duration·같은 unit conflicting outcome | exact variant/hash/reference·conflict 거절·float/rounding/생성 clock 대체 없음 |
| AND-A09 | multi-role/복수 reason·candidate/related entry/prior baseline·direct refs | 원 semantic membership identity·모든 근거 보존, 7→4 role 임의 cast 없음 |
| AND-A10 | Analysis unit page·membership 중복·다른 Revision/누락 exact UnitID | approved dedup/total/order·Record bounded batch 완전 대응, postfilter/skip 없음; LUC-A06 |
| AND-A11 | evidence metric 문맥/flat/bundle·큰 allocation fan-out·raw-only | LP05 채택 범위·완전 chain/approved masking·raw 미복원; LUC-A08~10 |
| AND-A12 | descriptor/payload/section/count/hash 불일치·중복 key/ID·UTF-16 역전·unsafe number | pinned bytes/schema/oracle·독립 actual counts/closure 검증, 수정 후 통과/partial success 없음 |
| AND-A13 | stream 초과/중단·seal 후 append/delete·취소/프로세스 재시작 | bounded spool·fixed stage incarnation·Close/cleanup/adoption 복구, VALIDATED 플래그만 신뢰하지 않음 |
| AND-A14 | create/grant update/commit 각 UNKNOWN·stale claim·retry/expiry·새 grants | 원 key/exact request·attempt/grant revision·권위 receipt 복구·새 key/이중 실행 없음 |
| AND-A15 | Analysis 성공/Book pointer 실패·삭제와 발행·ACK enqueue DB 실패 | 동일 실제 Tx 전체 rollback·current Guard, result 없는 COMPLETED/partial pointer/ACK 없음 |
| AND-A16 | ACK 전송 실패/성공 직후 crash·stale attempt/generation·404 전후 expiry | 동일 ACK 재전송·정확 stale binding/incident·expiry 종료, 재발행 없음 |
| AND-A17 | Book 삭제/Raw-only·purge 재시작·TTL 도래·Compute cancel 접수 | Record 권위·결과 보존/정리 분기·실제 부재와 checkpoint로만 완료 |
| AND-A18 | private R2/A2·A2 준비/실패·최종 Tx 실패/UNKNOWN·결과 TTL | R1/A1 유지·pair 원자 공개/원 receipt 복구·private read 권위·prepare≠PERSISTED; LUC-A16/17 |

## 다음 단계와 남은 결정

[AUC-01~10](../analysis-usecases/README.md)에 public 8개·내부 발행 2개의 C/Q/Result·req/res·read/Tx와
PENDING/Dispatch 접수 뒤 Worker 준비·once-only input binding을 작성했다. source 차이 12건·새 22개 계획은 기록/미실행으로 구분한다.
AP01~06은 logical/source/publish pin·Review 전역 통계·typed Metric/hash·selection·취소/오류·issuer/profile의 Context 후속 후보이며 미채택이다.
이 문서는 그 후보를 채택하거나 active schema를 수정하지 않는다. 이후 저장/Tx·Worker와 교차 Workflow를 구체화한다.
실제 DB/ID/checkpoint·snapshot·부하/장애 수용·명시 구현 전환 없이 업무 코드를 시작하지 않는다.
