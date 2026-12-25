# 분석 결과 발행·최신 포인터·ACK(U11) 격리 구현 검증

[D14-5](../docs/design/analysis-worker/result-publication-and-ack.md#d14-5-발행-tx)·[D14-6](../docs/design/analysis-worker/result-publication-and-ack.md#d14-6-ack)·[D14-7](../docs/design/analysis-worker/result-publication-and-ack.md#d14-7-최신-포인터)의
구현이다(2026-12-25). 봉인한 결과(`SEALED`)를 발행해 Run을 `COMPLETED`로 만들고, 그 사실을 Compute에 알린다.

이 단위에는 tick을 돌리는 Worker가 없다(후속: [U12](ANALYSIS_PIPELINE_VERIFICATION.md)가 연결했다). 새 migration은 없다. 쓰는 환경에는 `analysis/0012`·`0014`와
`tradingrecord/0012`가 있어야 하고, [U8](ANALYSIS_RESULT_STORAGE_VERIFICATION.md)의 삭제와 [U9](ANALYSIS_COMPLETED_RUN_VERIFICATION.md)의 조회가 먼저 배포돼 있어야 한다.
계약은 Context `3106d56`, ACK의 판정은 Compute `f7f6332`의 code와 대조했다.

## 구현

| 위치 | 내용 |
|---|---|
| [발행](../internal/modules/analysis/publication/internal/application/publish.go) | `Publish` tick. 봉인된 결과 하나를 선점해 한 Tx로 발행한다 |
| [ACK 전송](../internal/modules/analysis/publication/internal/application/acknowledge.go) | `Acknowledge` tick. outbox 하나를 보내고 응답을 저장한다 |
| [ACK 본문](../internal/modules/analysis/publication/internal/domain/acknowledgement.go) | 발행·삭제 폐기·다른 attempt 폐기의 고정 본문과 key |
| [Run](../internal/modules/analysis/internal/domain/run.go) | `Complete` 전이, 포인터 조건 셋(`TakesLatest`) |
| [Record capability](../internal/modules/tradingrecord/analysisadmission/internal/adapter/postgres/latest.go) | 잠긴 Book의 최신 Revision·포인터를 읽고 포인터를 옮긴다 |

## 규칙

- **한 Tx에서** 결과 `PUBLISHED`, Run `COMPLETED`, 포인터, Dispatch `PUBLISHED`, ACK `PENDING`이 함께 바뀐다. `published_at`, `completed_at`,
  `persistedAt`은 같은 DB 시각이다. 판정을 모두 마친 뒤에 쓴다.
- 결과 본문을 옮기거나 Compute를 부르지 않는다. payload 만료 뒤에도 발행한다.
- 발행이 실패하면 횟수 제한 없이 backoff한다. Run을 `FAILED`로 바꾸지 않는다. commit 응답을 잃으면 저장된 상태를 다시 읽어, 이미 발행됐으면
  아무것도 쓰지 않는다.
- 삭제가 먼저 접수됐으면 발행하지 않는다. Dispatch는 `OBSOLETE`, Run은 `RUNNING`에 남고 폐기 ACK를 넣는다. 봉인된 row는 삭제가 지운다.
- Record는 어떤 Run이 최신인지 판단하지 않고, Analysis는 `trading_books`를 직접 읽거나 쓰지 않는다. 포인터가 가리키는 Run이 없으면 보류한다.
- ACK는 저장한 byte와 key를 그대로 보낸다. 어떤 응답도 Run과 결과를 바꾸지 않는다.

## 설계에 없거나 다르게 한 것

| 항목 | 구현 | 이유 |
|---|---|---|
| 수신 중에 삭제를 발견 | descriptor를 이미 읽었으면 폐기 ACK, 아니면 ACK 없이 `OBSOLETE` | ACK를 위해 Compute를 새로 부르지 않는다. payload는 runtime 삭제가 지운다 |
| 다른 attempt의 결과 | 폐기 ACK를 보내고 Run은 `POLL_HELD` | 폐기 뒤 Run을 어떻게 닫을지는 C7이다 |
| 살아 있는 Run에 generation이 `0`이 아닌 결과 | ACK 없이 보류 | "낮은 generation"이 아니므로 폐기 사유가 계약에 없다 |
| 만료 전 `410` | `HELD` | 만료 전 `404`와 같게 다룬다 |
| Compute의 code가 없는 만료 전 `404`, `401`·`403`·`405` | backoff와 접근 거부 신호 | 주소나 인증의 배포 오류로 본다 |
| `400`·`422` | backoff와 운영 신호 | 표의 "그 밖"이다. 같은 본문이라 저절로 풀리지 않는다 |
| lease | 발행과 ACK 모두 1분. 호출 timeout은 그 절반 이하 | 발행은 Tx 하나다. **측정하지 않았다** |

## 수용 기준

[통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_publish_test.go)가 실제 수신 code가 봉인한 결과로 확인했다.

| ID | 결과 | 확인한 것 |
|---|---|---|
| ARP-A07 | 통과 | 다섯 table의 쓰기를 각각 거절시켜 아무것도 남지 않음, commit 미전송·응답 유실, 두 Worker의 선점, 잠금을 기다리다 lease를 잃은 발행 |
| ARP-A08 | 통과 | Session·Book·Account 삭제와 발행의 두 순서(발행이 먼저인 쪽은 Tx 중간에 삭제를 대기시킴). 삭제가 끝나면 결과·ACK·포인터가 남지 않음 |
| ARP-A09 | 통과 | 접수 순서·역순 완료, 같은 접수 시각, 이전 Revision, `publishAsLatest=false`, 발행이 Book을 기다리는 동안 바뀐 최신 Revision |
| ARP-A10 | 통과 | 응답 15가지, 응답을 여덟 번 잃은 뒤 같은 byte·key의 재전송, 폐기 사유 둘, 늦은 응답과 삭제된 row |

발행한 Run을 U9의 HTTP로 읽어 `resultHash`·`evidenceHash`·`resultId`가 저장한 결과와 같음을 확인했다. ACK 본문 세 가지는 Compute `f7f6332`의
request schema로 검증했다(`TRADING_REVIEW_TEST_COMPUTE_SRC`를 준 실행에서만). Compute의 ACK 저장 code를 실행한 것은 아니다.

결함 열두 가지를 넣어 test가 모두 잡는지 확인했다. 그 과정에서 두 test를 보강했다(수신 전 결과를 발행이 집지 않음, 다른 claim이 아직 `PENDING`인 ACK에 늦은
응답을 쓰지 않음).

기존 test 두 개의 기대값을 바꿨다. 다른 attempt의 결과와, 다운로드·staging 중 삭제된 결과에 이제 폐기 ACK 하나가 남는다.

## 실행

2026-12-25, Windows 11, Go 1.27.4, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55483`, `refinvest_integration`)다. 기존 DB는 쓰지 않았다.
[U10](ANALYSIS_RESULT_RECEIPT_VERIFICATION.md#실행)과 같은 저장소 밖 socket overlay를 썼다.

| 검사 | 결과 |
|---|---|
| `gofmt`, `go vet ./...`, `go build ./cmd/...`, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 578개(test마다 process 하나, 동시 4개) | 첫 실행 통과 560, 실패 8, 건너뜀 10. 실패 8개는 단독 재실행에서 모두 통과 |
| 나머지 package 68개 | 첫 실행 통과 67, 실패 1(`internal/bootstrap`의 test 2개). 두 test는 재실행에서 통과 |

- 실패 8개 중 4개는 실행 중 PC가 3시간 23분 절전에 들어가 test 제한 시간을 넘긴 것이다.
- 나머지는 local listener를 여는 test의 시작 실패나 시간 초과다. `TestBookDeletionWorkerMainCompletesAndResumes`는 로그에 WinError 10014가 남았다. 이 test와
  `TestImportSessionGETMainIndependentSelection`은 재실행에서도 한 번 더 실패한 뒤 3회 연속 통과했다. 나머지 실패의 원인은 따로 밝히지 않았다.
- 건너뛴 10개는 크기 측정, 실제 Compute 실행처럼 환경 변수를 준 때만 도는 test와 다른 test가 부르는 보조 process다.

## 하지 않은 것

- Worker·설정 연결, 실제 Compute와의 접수→`COMPLETED`→ACK(ARP-A11), 발행 Tx 시간의 측정(ARP-A12)은 U12다.
- 실제 Compute는 없는 route에도 `JOB_NOT_FOUND`를 준다([U7 기록](ANALYSIS_RENEWAL_VERIFICATION.md)). 주소를 잘못 설정하면 ACK가 `HELD`로 멈춘다
  (후속: [U12](ANALYSIS_PIPELINE_VERIFICATION.md#없는-route와-없는-job)가 구분한다).
  결과는 이미 저장돼 있어 Run에는 영향이 없고, Compute payload는 만료로 지워진다.
- `HELD` ACK와 보류한 Run을 다시 진행하는 운영 절차. Book 조회 응답의 `latestAnalysisRunId`(C8).
- `go test -race`, Linux(CI).
