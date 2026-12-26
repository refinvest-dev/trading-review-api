# 분석 결과 수신·검증·staging(U10) 격리 구현 검증

[D14의 구현 후속 단위](../docs/design/analysis-worker/result-publication-and-ack.md#구현-후속-단위) 중 U10이다(2026-12-25).
[U6](ANALYSIS_POLL_VERIFICATION.md)이 `RESULT_READY`로 남긴 job의 결과를 받아 검증하고 `SEALED` stage로 저장한다(D14-2의 1~6단계).

**발행하지 않는다.** 성공해도 Run은 `RUNNING`·`PERSISTING_RESULT` 그대로이고 `COMPLETED` 전이, 최신 포인터, ACK는 U11이다.
tick을 돌리는 Worker는 없고 Main이 조립하지 않는다. `migrations/analysis/0014`는 테스트 schema에만 적용했다.
**분석 접수는 활성화하지 않는다.**

후속(2026-12-26): 이 기록의 결과 형식은 V1이다. 지금은 [결과 V2](ANALYSIS_RESULT_V2_VERIFICATION.md)만 받는다.

대조한 source: Context `3106d56`의
[Result Delivery](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md)·
[Result Integrity](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md)·`openapi/compute-api.yaml`,
Compute `f7f6332`의 결과 생성·전달 code(읽기만 했다).

## 구현

| 위치 | 내용 |
|---|---|
| [`analysis/0014`](../migrations/analysis/0014_result_receipt.sql) | Dispatch의 수신 실패 수, 전송 불일치 기억, payload 만료 시각, `RESULT_READY` due index. `0013`(U7)에는 의존하지 않는다 |
| [descriptor 판정](../internal/modules/analysis/publication/internal/domain/descriptor.go) | D14-3의 비교를 그 순서로 |
| [payload 검증](../internal/modules/analysis/publication/internal/domain/verify.go)·[item 규칙](../internal/modules/analysis/publication/internal/domain/item.go) | 한 번 읽으며 구조·정렬·canonical 표기, 참조, 여섯 section·`metricHash`·manifest·`resultHash` 재계산 |
| [Compute client](../internal/modules/analysis/publication/internal/adapter/compute/client.go) | descriptor와 payload의 GET. HTTPS만, redirect·압축 해제 없음, 다운로드 기한은 별도 설정 |
| [흐름](../internal/modules/analysis/publication/internal/application/receive.go)·[staging](../internal/modules/analysis/publication/internal/application/stage.go) | claim, 확인, 수신, 검증, bounded batch, seal, 실패·보류·backoff |
| [PostgreSQL](../internal/modules/analysis/publication/internal/adapter/postgres/store.go) | sealed가 없는 `RESULT_READY`만 선점. chunk와 색인 row |
| [spool 대여](../internal/modules/tradingrecord/contract/revisionfiles/revisionfiles.go) | 기존 암호화 spool을 Revision 범위로 빌린다. 열려 있는 동안 그 Revision의 파일 삭제가 기다리고, 남은 파일은 기존 sweep이 지운다 |
| [조립](../internal/bootstrap/analysis_publication.go) | `NewAnalysisPublication`. 결과 ID는 기존 Snowflake 할당기로 업무 Tx 밖에서 발급 |

## 규칙

- 모든 쓰기는 Account→Book→Session→Run→Dispatch를 잠근 Tx에서, claim이 현재이고 lease가 남았고 삭제가 접수되지 않았을 때만 한다.
- 받은 byte를 세고 SHA-256을 확인한 뒤에만 parse한다. 검증 때와 chunk 저장 때 spool에서 읽은 byte를 다시 hash한다. 이때의 불일치는
  로컬 디스크 문제로 보고 다시 받는다.
- 여러 단계가 함께 틀리면 D14-4에서 **가장 앞선 단계**의 code를 남긴다. payload 안의 순서와 무관하다. 단, 구조·정렬 오류(3단계)는
  거기서 읽기를 끝낸다.
- 실패한 Run은 `retryable: false`이고 stage를 같은 Tx에서 지운다. 삭제로 닫힌 Run은 실패로 바꾸지 않고 `OBSOLETE`로 둔다.
- 일시 오류는 5초에서 5분까지의 저장된 backoff로 횟수 제한 없이 다시 하고, 만료 시각이 지나면 `RESULT_PAYLOAD_EXPIRED`로 닫는다.
- 새 claim은 봉인되지 않은 앞 stage를 지우고 다시 만든다. `SEALED` stage가 있으면 선점하지 않고 Compute에 묻지 않는다.
- Metric 색인 JSON에는 공개 필드만 둔다. `scalarInputs`·`relationIds`·`membershipIds`·`metricHash`는 원본 chunk에만 있다.

## 설계에 없거나 다르게 한 것

| 항목 | 구현 | 이유 |
|---|---|---|
| 다른 attempt·generation의 결과 | `POLL_HELD`(`STALE_RESULT`)와 운영 신호 | D14-6의 폐기 ACK(`DISCARDED_STALE`)가 U11이다. 후속: [U11](ANALYSIS_PUBLICATION_VERIFICATION.md)이 다른 attempt의 결과에 폐기 ACK를 더했다. Run은 계속 보류한다 |
| Compute에 job·결과가 없음 | 만료 시각을 모르면 보류, 알면 만료까지 backoff | 모르면 기다림이 끝나지 않는다. C7의 "보류"를 따랐다 |
| schema에 맞지 않는 JSON descriptor | `RESULT_SCHEMA_UNSUPPORTED` | 표에 없다. JSON이 아니면 중간 장비의 응답으로 보고 backoff한다 |
| G9 package 이름 | `analysis/publication` | U11이 여기에 더한다 |
| G11 spool | `tradingrecord` 공개 contract로 대여 | 삭제 lock·표식·sweep을 새로 만들지 않는다 |
| ID 길이 | membership ID 1,024 byte 초과는 `RESULT_SCHEMA_UNSUPPORTED` | index row에 담기지 않는다. 계약에는 상한이 없다 |
| 기본값(G10) | lease 15분, 호출 20초, 다운로드 5분, Tx당 chunk 4 MiB·색인 2,000 row | **측정하지 않았다** |

### 계약 문구와 Compute가 다른 곳

앞의 두 줄은 Compute의 출력을 받아들인다. 문구의 정정은 Context에서 한다. 셋째 줄은 계약을 따른다.

| 항목 | 계약 | Compute |
|---|---|---|
| observation `attributes` 순서 | 이름순 | `(reviewUnitId, name, value)`. vector도 같다 |
| `SELECTION_BOUNDARY` membership의 `reasons` | `EXCLUDED`가 아니면 빈 배열 | 감사한 사유를 담는다. 정렬된 집합인지만 확인한다 |
| 배정 금액 tuple 순서 | `(recordId, currency)` | `(recordId, amount, currency)`. 한 record에 통화가 둘 이상일 때만 다르며, 그때 Go는 `RESULT_PAYLOAD_PARSE_FAILED`로 거절한다. 실제로 생기는지는 확인하지 않았다 |

`TRADING_ANALYTICS_RESULT_INTEGRITY.md`의 정렬은 UTF-16 code unit 순서이고 Compute는 Python 문자열 순서다. 기본 평면 밖의 문자가 있는
ID에서만 달라지며, 그때 Go는 `RESULT_PAYLOAD_PARSE_FAILED`로 거절한다. 현재 ID 형식에서는 생기지 않는다.

## 수용 기준

| ID | 결과 | test |
|---|---|---|
| ARP-A04 | 통과 | [vector](../internal/modules/analysis/publication/internal/domain/verify_test.go): 계약의 고정 vector(byte 동일 사본)에서 여섯 section hash·`evidenceHash`·`resultHash` 재현, 실패 단계별 code 약 40가지. [통합](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_publication_test.go): 실패한 Run에 결과·ACK row 없음 15가지 |
| ARP-A05 | 통과 | 상한·길이·SHA·중단·만료·encoding. 길이·SHA는 claim을 넘어 한 번 더 받은 뒤 닫음. 모든 경우에 spool이 남지 않음 |
| ARP-A06 | 통과 | 다운로드 중과 staging batch 사이의 삭제 접수에서 row가 남지 않고 삭제가 끝까지 완료. 모든 COMMIT을 하나씩 잃어도(전송 전·응답 유실) 같은 결과로 봉인. 늦은 Worker는 쓰지 않음. `SEALED`는 Compute 없이 유지되고 Session 삭제가 지움 |

test가 결함을 잡는지 여섯 가지를 바꿔 확인했다(앞 stage 유지, claim 확인 약화, 삭제 확인 제거, 봉인된 결과의 재선점, SHA 생략, 닫을 때
stage 유지). 처음에 claim 확인과 삭제 확인 두 가지를 놓쳐 test를 보강했고 이후 모두 실패로 드러난다.

통합 test의 결과는 격리 Revision의 실제 review unit·record를 가리키도록 만든 **작은 합성 결과**다.

## 실행

2026-12-25, Windows 11, Go 1.27.4, 이 검증만을 위해 만든 PostgreSQL 17 cluster(`::1:55483`, `refinvest_integration`)다.
5432·5433의 기존 DB는 쓰지 않았다. U8과 같은 이유로 socket 생성을 다시 시도하는 저장소 밖 overlay를 `GOFLAGS`로 썼다.

`main` `b7d71ab`(U7 병합 뒤) 위에서 실행했다.

| 검사 | 결과 |
|---|---|
| `go build ./cmd/...`, `go vet ./...`, 바꾼 Go 파일의 gofmt | 통과 |
| `importcreate`·`bookdeletion` 563개(test마다 별도 process, 동시 4개) | 548 통과, 5 실패, 10 skip |
| 나머지 package | 67 통과, 1 실패(`internal/platform/httpserver`) |
| U10의 통합 test 9개와 `internal/architecture`, 새 package의 단위 test | 모두 통과 |

**실패는 전체 실행에서 난 그대로 적었다.** U10의 test는 없다. 다섯 test와 `httpserver`는 단독으로 다시 실행해 각각 한 번 이상 통과했다.

- `httpserver`는 listener의 WinError 10014이고 단독 세 번 중 한 번 다시 실패했다.
- `TestImportCreateMainSelectionAndPreparation`, `TestNormalizationWorkerMainPublishesAnAdmittedRun`은 test가 띄운 process가 listen하지 못했다.
  두 실행 파일을 동시에 반복하면 이 변경에서 7번 중 1번·6번 중 2번, 변경이 없는 `main` 사본에서 7번 중 3번·5번 중 2번 실패했다.
  이 변경 때문이라는 증거는 없고, 정확한 원인은 확인하지 않았다.
- `TestAccountDeletionHTTP…` 세 개는 `context deadline exceeded`였고 단독 실행은 모두 통과했다.

skip 10개는 별도 환경 변수가 필요한 측정·실제 Compute test와 다른 test가 부르는 보조 process다. 그 전에 여덟 묶음을 한꺼번에 돌린
실행은 대량 timeout으로 실패해 근거로 쓰지 않는다.

**미실행.** `go test -race`, Linux(CI), 실제 Compute가 만든 payload의 수신, 큰 결과의 시간·heap·DB 크기([ARP-A12](../docs/design/analysis-worker/result-publication-and-ack.md#수용-기준-초안)).
검증은 item 하나씩 읽지만 ID 집합과 색인 row는 메모리에 두므로, 최대 크기에서의 사용량은 U12에서 재야 한다(후속: [측정 결과](ANALYSIS_PIPELINE_VERIFICATION.md#arp-a12-큰-결과)).

## 하지 않은 것

- 발행 Tx, `COMPLETED`, 최신 포인터, ACK와 폐기(U11), 완료 Run의 공개 표현(U9), Worker·설정 연결(U12).
- 실제 Compute는 없는 route에도 `JOB_NOT_FOUND`를 준다([U7 기록](ANALYSIS_RENEWAL_VERIFICATION.md)). 주소를 잘못 설정하면 처음 확인하는 결과가
  모두 보류된다. Run을 실패로 바꾸지는 않지만 자동으로 풀리지 않으므로 U12 전에 구분 방법을 정한다.
  후속: [U12](ANALYSIS_PIPELINE_VERIFICATION.md#없는-route와-없는-job)가 구분한다.
- 보류한 결과를 다시 진행하거나 닫는 운영 절차([C7](../docs/design/analysis-worker/poll-grant-and-retry.md#context에서-먼저-정할-것)).
- 기존 DB migration, 운영 역할·권한, 결과 ID node의 운영 등록.
