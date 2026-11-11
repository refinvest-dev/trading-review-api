# Analysis 상태·목록·Review Query

상태: [Use Case 카드](README.md). 모든 Query는 현재 owner/Guard를 확인하며 durable 작업을 생성/수정하지 않는다.

## AUC-02 — PollTradingAnalysisStatus

| 항목 | 상세 |
|---|---|
| Query | GetAnalysisRunQuery: owner scope, AnalysisRunID |
| Result | AnalysisRunResult: exact Run/Book/Revision·4상태/progress·pinned Config/VersionSet/hash·quality·시각·상태별 result/failure |
| public | GET `/trading-analysis-runs/{analysisRunId}` → TradingAnalysisRun, 200/401/404/410 |
| Port/snapshot | scoped Run Reader + Record 현재 Guard. 원 source/result binding·parent와 projection을 동일 논리 snapshot으로 확인 |

poll은 Go 영속 상태 조회다. browser GET마다 Compute poll/grant refresh·result 다운로드·새 dispatch를 실행하지 않는다.
Worker가 별도 갱신한 상태를 읽으며 dependency 오류를 PENDING/404로 숨기지 않는다.
PENDING은 input preparation pending일 수 있다. existing QUEUED 단계로 표현하고 inputHash/두 artifact가 아직 없다는 사실을
public response에 새 필드로 추가하지 않는다. DISPATCHING은 create 준비/원 binding·실행 진전의 의미와 함께 후속 Worker 명세에서 정합화한다.
COMPLETED에는 resultId/resultHash/evidenceHash/completedAt, FAILED에는 safe failure/completedAt이 필요하다.
Run terminal과 Compute retryable attempt failure·취소 intent·purge/ACK 상태를 섞지 않는다.
public CANCELLED는 없고 새 enum/임의 failure mapping은 AP05 후속 조건이다. old version unavailable이어도 보존 상태 조회와 재실행 가능성은 분리한다.

## AUC-03 — ListTradingAnalysisRuns

| 항목 | 상세 |
|---|---|
| Query | ListAnalysisRunsQuery: owner scope, BookID, page, size |
| Result | AnalysisRunPageResult: items/full TradingAnalysisRun, page, size, total |
| public | GET `/trading-books/{tradingBookId}/analysis-runs`, 200/401/404 |
| Port/snapshot | Book 접근·visible Run set·items/total의 동일 논리 snapshot, bounded page |

page≥0·size 1~100·checked offset과 현재 parameter default를 지킨다. items는 단건과 같은 4상태 union이며 요약 타입으로 바꾸지 않는다.
부재/foreign parent를 빈 목록으로 성공시키지 않는다. 존재하는 빈 Book·범위 밖 page는 parent 판정 뒤 정확 total/items를 반환한다.
우선 정렬은 createdAt DESC·명시 opaque ID binary ASC tie-break 후보(AP06)다. ID를 숫자/시간으로 파싱하거나 DB 반환 순서에 의존하지 않는다.
새 Run이 생긴 서로 다른 page 요청 사이 동일 snapshot은 현재 보장하지 않는다. 한 응답의 items/total만이라도 서로 다른 SELECT snapshot을 섞지 않는다.
삭제된 owned Book·invalid/overflow page·dependency 오류는 현 operation에 누락된 response가 있어 Context 정합화가 필요하다.

## AUC-04 — GetTradingReview

| 항목 | 상세 |
|---|---|
| Query | GetTradingReviewQuery: owner scope, AnalysisRunID |
| Result | TradingReviewResult: published result의 Run/Revision·Config/VersionSet·quality·세 Metric·V1 Findings[]·원 hash/근거/lineage/시각 |
| public | GET `/trading-analysis-runs/{analysisRunId}/review`, 200/401/404/409/410 |
| Port | result-bound Analysis Reader + Record 현재 Guard/완전 Revision quality·provenance 조회 |

공개 완료 결과만 조회한다. nonterminal/FAILED에 결과를 합성하지 않으며 미공개 stage나 다른 latest Run으로 대체하지 않는다.
retained Go result 조회는 Compute terminal payload/ACK receipt의 24h TTL과 독립적이다. Compute result가 expired/ACKed라는 이유로
검증·발행된 Go result를 다시 계산하거나 410으로 바꾸지 않는다. 실제 Go 삭제/보관 availability는 현재 lifecycle대로 판정한다.
서버가 Metric 계산을 다시 실행하지 않고 당시 고정된 값/Config·VersionSet·result/evidence hash를 반환한다.
V1 disabled Finding은 []지만 세 Metric의 findingEligibility는 보존한다.

현재 TradingReview의 필수 전역 population/eligible/excluded/reason counts는 세 Metric의 서로 다른 모집단에서 바로 유도되지 않는다.
합산·첫 Metric 복사·section 길이 대입·union을 임의 분모로 쓰지 않는다. AP02는 versioned Review에서 per-Metric count를
권위로 두고 미정의 전역 통계를 분리/제거하는 방향을 권장하며 현재 required schema는 유지한다.
qualitySummary는 완전 TradingQualityReport다. stripped base/0/빈 issue를 완전 응답으로 위장하지 않는다.
createdAt·lineage의 공개 의미/legacy 근거와 Metric typed 값·hash/reference는 AP02~04를 먼저 채택해야 한다.
full quality/Metric refs의 크기를 bounded 조회/직렬화·Core proxy 한도에서 검증하며 silent truncation·새 GET 413을 도입하지 않는다.

세 Query의 request 취소는 해당 read/stream만 종료한다. commit된 Run/삭제·Worker를 취소하지 않으며 public idempotency key를 요구하지 않는다.
현재 서비스/사용자 위임 오류와 public safe code/message·trace/no-store/cache 규칙은 별도 ingress 계약에서 확정한다.
