# Analysis 저장 source 리뷰·수용 계획

상태: [저장 설계](README.md)의 조사 기록·미실행 계획. source 비교·문서 검증과 실제 SQL/경합/이관 테스트를 구분한다.

## source 대조

| ID | 관측 근거 | Go 설계의 처리 |
|---|---|---|
| AST-R01 | [Core input builder](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt)의 @Transactional prepare 안에서 Artifact put | 장시간 hash/export/Storage를 admission/최종 Tx 밖으로 분리. durable preparation/adoption·BindOnce 필요 |
| AST-R02 | [Core source Reader](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt)는 UUID cast·Session ACCEPTED/not deletion_pending·parent SHARE | mixed ID·현재 data lifecycle·별도 private R2 source capability. 과거 SQL의 guard/잠금 순서를 전체 writer 보장으로 일반화하지 않음 |
| AST-R03 | 같은 Reader는 header 후 records/evidence/supplement를 나눠 읽고 fetchSize=128·C collation 사용 | fetch size만으로 전체 메모리/스냅샷/정본 UTF-16 정렬을 보장하지 않음. bounded spool·complete proof·정렬 key 검증 |
| AST-R04 | [Core local store](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalTradingAnalyticsArtifactStore.kt)는 immutable content-addressed reference·암호화/workspace·Revision 단위 purge | stable ref/hash 보존과 shared adoption·cleanup control·UUID parser/저장 배치 인계. Run cleanup에서 Revision 전체 purge 금지 |
| AST-R05 | [Compute identity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/analytics/identity.py)·[Core identity builder](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt)는 두 Artifact의 stable 필드/Config/전체 VersionSet를 hash | Run creation과 later complete binding 구분·Locator/TTL 별도. logical/public/create/grant fingerprint를 통합하지 않음 |
| AST-R06 | [Compute repository](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py)는 독립 create key/fingerprint·Run/active logical 충돌·자기 lease/attempt/cutoff 저장 | Compute runtime table/트랜잭션을 Go Store로 이관하지 않음. Go durable 의도·UNKNOWN과 protocol 원 identity 보존 |
| AST-R07 | [Compute result integrity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/analytics/result_integrity.py)는 정확 6 section·3 Metric·Finding=[]·원 section/hash 검증 | bounded sealed stage→exact incarnation MarkVerified→원자 공개. wrapper/조회용 index가 원 hash 모델을 덮지 않음 |
| AST-R08 | [정본 Persistence](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_PERSISTENCE.md)의 analysis logical key·active/success 유일성·create+dispatch/terminal Tx와 [AP01](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_ANALYSIS_CONTRACT_DRAFT.md) | exact source/publish/replay·실패 새 접수는 미채택. hash 필드/SQL unique scope를 저장 편의로 새로 정의하지 않음 |
| AST-R09 | [Go Runner](https://github.com/refinvest-dev/trading-review-api/blob/61d93bf434eb49d4f4f29a73cf46daab26e554d4/internal/platform/database/runner.go)는 scope active/pool/nested·commit UNKNOWN/cleanup·명시 isolation, [ownerquery bridge](https://github.com/refinvest-dev/trading-review-api/blob/61d93bf434eb49d4f4f29a73cf46daab26e554d4/internal/bootstrap/ownerqueries.go)는 Record 조회만 조립 | 동일 scope Analysis binding·publication/read bridge·실제 전체 lock graph는 후속. 기술 CI 성공을 업무 수용으로 승계하지 않음 |
| AST-R10 | [정본 lifecycle](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_DATA_LIFECYCLE.md)·[Analytics delivery](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md)와 기존 AP05/ADR-073 DRAFT | normal access와 purge/ACK control 분리·Raw-only 보존·원 attempt/generation stale ACK·취소 terminal/최종 판단 창 미확정 유지 |

Core source는 비교한 builder/reader/storage 범위다. 그것이 Analysis 전체 Run/Publication 구현이나 실제 운영 DB inventory라는 뜻은 아니다.
Go의 미채택 기술 후보·Context 제품 후보·실제 source 사실을 같은 완료 상태로 합치지 않는다.

## 새 수용 계획 — 모두 미실행

아래 AST-A01~24는 실행한 테스트가 아니다. 기존 AND/AUC/LUC·AR 계획과 연결하며 같은 업무 조건을 새로 채택하지 않는다.

| ID | 시나리오 | 필요한 Then / 연결 |
|---|---|---|
| AST-A01 | 같은 key·서로 다른 Book 동시 접수 | namespace fence 하나·각 current Guard 뒤 동등성 판정·한 원 receipt, target별 key 분할 금지; AR-G01 |
| AST-A02 | replay 중 current VersionSet/default 변경·publish 의도 불일치 | 최초 resolve/full binding 유지·정확 conflict, 새 dispatch 없음; AP01 |
| AST-A03 | valid zero-unit V2 vs V1/legacy/proof 누락 | 유효성 구분·불가 시 Run/artifact/dispatch 이전 거절; AND-A04 |
| AST-A04 | Run Insert 뒤 Dispatch/mapping 저장 실패 | 접수 Tx 전체 rollback·반쪽 Run 없음 |
| AST-A05 | 첫 Artifact 생성 뒤 종료·두 번째 생성 실패 | incomplete binding 없음·원 intent 복구·후보 cleanup ownership 유지 |
| AST-A06 | BindOnce 동시 실행·다른 hash/reference·lease 교체 | 원 pair 한 번만 채택·exact Existing 또는 거절·다른 worker 자원 purge 금지 |
| AST-A07 | input binding commit 응답 유실·SELECT miss | 원 fence/receipt로 해소 전 UNKNOWN·adopted 파일 조기 삭제/재bind 없음 |
| AST-A08 | 외부 export/Storage/Compute가 오래 걸림 | business Tx/parent lock을 I/O 동안 유지하지 않음·bounded spool/Close·durable 재개 |
| AST-A09 | Tx 없음/foreign pool/종료 scope·중첩·callback panic/취소 | fallback 없는 오류·cleanup/원인 보존·capability 재사용 거절; ADR-0001 |
| AST-A10 | admission/publication/delete/cleanup·암묵 FK/unique 경합 | 전체 graph 같은 상대 순서·queue→parent 역순 없음·post-lock 시각/CAS |
| AST-A11 | verified stage seal 뒤 append/교체·이전 incarnation 검증 receipt | 내용 변경 거절·발행 불가, count flag만으로 통과 없음 |
| AST-A12 | section/Metric 누락·reference/hash/byte cap 불일치 | strict 독립 검증 실패·부분 공개/보정/PERSISTED ACK 없음; AR-G03/04 |
| AST-A13 | 같은 결과 중복 발행·다른 source/attempt가 같은 hash 주장 | full binding Existing만 원 receipt 반환·새 result/outbox/pointer 중복 없음 |
| AST-A14 | 일반 공개 뒤 pointer/Outbox 변경 실패 | 결과/Run/Record pointer/ACK 모두 rollback·원 pointer 유지 |
| AST-A15 | R2 성공 뒤 A2 실패·최종 commit 응답 유실 | known-abort는 R1/A1 유지·UNKNOWN은 원 receipt로 이전/새 pair 전체를 복구·부분/중복 공개 없음 |
| AST-A16 | parent/Run 변경·empty/out-of-range page·동시 삭제 | 한 응답의 parent/visibility/items/total 일관·404/빈 목록 보정 없음; AR-G04 |
| AST-A17 | composite Reader shared lock·미참여 writer·취소/대기 | 전체 writer 전제 검증·lock 종료/삭제 commit 순서·실측 부하. 일부 참여만으로 보장 주장 금지 |
| AST-A18 | supplementary Unicode/BMP ID·동일 시각·offset overflow | 정본 selection 순서/별도 Run tie-break·checked 산술·page total 단위 유지 |
| AST-A19 | Record exact batch 누락/추가/다른 Revision·direct/복수 role | source 완전성 실패 또는 완전 원 순서·unit/membership/allocation/direct totals 분리 |
| AST-A20 | 큰 allocation chain·Object fetch 중 purge·false/0/null/[] | chain 비분리·bounded 수신/현재 Guard 재검증·의미 손실/가짜 기본값 없음; AR-G05 |
| AST-A21 | 발행 commit 후 ACK 실패·전송 성공 직후 종료 | 결과 재발행 없이 고정 ACK만 재전송·payload와 disposition 불변 |
| AST-A22 | Book 삭제 commit과 발행·count capture 경쟁, Raw-only | 삭제 뒤 새 공개/접근 차단·정확 closure/count/checklist·Raw-only는 기존 결과 보존 |
| AST-A23 | cancel 접수/TTL만 경과·Root purge 뒤 재시작 | component 실제 부재 전 COMPLETED 아님·정당 control/ACK/cleanup 재개·새 stale 사유 없음 |
| AST-A24 | UUID/Snowflake·기존 reference/JSON/시각/lineage·UNKNOWN intent 인계 | 원 값/hash/권한/receipt 보존·Core TR 중단·동일 DB TR만 인계·실제 history/복구 증거 |

## 이번 산출물과 후속 작업

이번 확인은 고정 source·기존 명세 대조와 문서 링크/형식 검사다. AST 24개·실제 SQL/EXPLAIN·DB 경합/부하·
auth/HTTP/Storage/Compute 통합·새 Go Analysis E2E·운영 인계는 실행하지 않았다.
기존 기술 기반/Context 정적 검사·다른 SHA의 integration sync/smoke는 해당 범위의 과거 증거다.
문서/CI merge가 AP01~06 채택·새 ingress/view/profile 활성화·업무 구현 전환을 의미하지 않는다.

[Analysis Worker 실행 명세](../analysis-worker/README.md)에 preparation/create UNKNOWN·grant revision/최초 receipt·
Go lease/Compute attempt·서로 다른 시계/예산·result/ACK·종료/cleanup checkpoint와 Analytics remote absence gate를 구체화했다.
후속은 소비자별 저장 Port/SQL·전체 FK/unique graph와 물리 인계 검증이다.
authority/write 선형화·실패 Run 새 접수·현재 POST 오류 중계·unexpected Compute CANCELLED public mapping·
private R2/A2 최종 결정/ACK 창·원 logical/source/hash projection은 Context gate로 남긴다.
