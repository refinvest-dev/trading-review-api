# Normalization Worker 모드·정리·grant 경로 격리 구현 검증

[Go Normalization Worker 인수 설계](../docs/design/normalization-worker/go-takeover-plan.md)의 S6 중 이 저장소 범위다.
[S1](NORMALIZATION_READ_GRANT_VERIFICATION.md)~[S5](NORMALIZATION_PUBLICATION_VERIFICATION.md)의 tick을 기본 off인
Worker 모드로 묶고, API process에 원본 다운로드 경로를 선택적으로 붙인다.
아래 [서비스 E2E](#서비스-e2e)가 로컬 Windows에서 성공 경로를 실제 Compute로 확인했다. **운영 활성화는 하지 않았다.**

대조 기준: Context `0054ec2`, Core `fca3440`, Compute `a1c3e52`.

## 켜기 전 조건

Core가 함께 쓰는 DB에서는 **Core의 정규화 scheduler를 먼저 꺼야 한다.** 같은 DB를 쓰는 모든 Core instance에
`refinvest.trading-review.normalization.scheduler-enabled=false`(`REFINVEST_TRADING_NORMALIZATION_SCHEDULER_ENABLED`)를 적용하고 재기동한다.
이 설정은 위 대조 기준 이후 [core-api#206](https://github.com/refinvest-dev/core-api/pull/206)(`449db38`)에서 추가됐다. Backtest dispatch는 계속 동작한다. Go는 Core의
설정을 확인할 수 없으므로 이 모드는 두 writer를 스스로 막지 못한다. 설정은 접수를 막지 않으며 진행 중 Core Run의 처리와
원본·키 인계도 남아 있다([전환 조건](../docs/design/normalization-worker/go-takeover-plan.md#전환-조건),
[Core 전환 절차](https://github.com/refinvest-dev/core-api/blob/449db38846d070db99b8bb6a8a78a8f9dbd5d2d3/operations/NORMALIZATION_CUTOVER.md#core-scheduler-switch)).

## Worker 모드

`TRADING_REVIEW_WORKER_MODE=normalization`. 접두사는 `TRADING_REVIEW_NORMALIZATION_`이다.

| key | 내용 |
|---|---|
| `WORKSPACE_ROOT` | 삭제 Worker가 비우는 Run workspace |
| `RAW_ROOT`, `STORAGE_ID`, `KEY_FILE`, `KEY_VERSION` | 원본 저장소와 DEK를 감싼 key |
| `GRANT_SECRET_FILE`, `GRANT_BASE_URL` | grant token secret(32 byte)과 API process의 https origin |
| `COMPUTE_ORIGIN`, `COMPUTE_CA_FILE` | Compute. credential은 `REFINVEST_INTERNAL_API_KEY` |
| `REQUEST_TIMEOUT`, `LEASE`, `RESULT_LEASE` | 기본 20초·1분·15분. Core 관측값이며 측정하지 않았다 |
| `INTERVAL`, `POLL_INTERVAL` | 기본 5초·5초 |

DB 연결은 6개 이상이어야 한다. `LEASE`는 `REQUEST_TIMEOUT`의 3배, `RESULT_LEASE`는 45배 이상이어야 한다.

job은 submit, poll, result(수신·검증·발행), ACK, cleanup 다섯 개이고 각자 loop를 가진다. 긴 결과 전송이 다른 job의
lease를 넘기지 않게 하기 위해서다. 한 번에 최대 20건을 처리하고 `INTERVAL`만큼 쉰다. 모든 job의 마지막 tick이
성공해야 ready다. 로그에는 job 이름과 `tick_failed`·`tick_deadline`만 남긴다.

종료 신호를 받으면 새 claim을 멈추고, 진행 중인 tick은 `DRAIN_TIMEOUT` 동안 끝낼 수 있다. 그 뒤에는 취소한다. 취소된
tick은 결과를 기록하지 않고 lease 만료 뒤 다시 처리한다. result job이 스스로 lease의 90%를 다 쓴 경우는 다르며
[실패한 시도로 기록한다](NORMALIZATION_RESULT_VERIFICATION.md#후속-lease-안에-끝나지-않는-결과). 모든 loop가 끝난 뒤에 pool을 닫으며, 끝나지 않으면 pool을
닫지 않고 비정상 종료한다.

## API의 grant 경로

owner runtime 파일의 `normalizationArtifactGrantsEnabled`와 `normalizationArtifactGrantSettings`(`root`, `storageId`,
`keyFile`, `keyVersion`, `secretFile`, `baseURL`, `maxConcurrent`, `downloadTimeout`)로 켠다. 기본은 꺼져 있고
위임 API에 덧붙이는 경로라서 그것만으로는 API가 시작하지 않는다. `GET /internal/trading-review/artifact-grants/{token}`만
grant handler로 보내며 그 밖의 요청은 그대로다. Worker와 원본 저장소·key·secret이 같아야 하고 Worker의
`GRANT_BASE_URL`은 이 API의 origin이어야 한다.

## 정리

| 대상 | 조건 |
|---|---|
| staging | Run이 `TERMINAL_FAILURE`·`OBSOLETE`·`PUBLISHED` |
| ACK 행 | `PENDING`이 아니고 Session이 없음 |
| spool 파일 | Run workspace의 배타 잠금을 얻을 수 있음(수신 중이 아님). 파일 나이를 보지 않는다 |

Core는 삭제가 접수된 `RESULT_READY` Run의 stage도 지운다. Go는 수신 tick이 그 header로 `DISCARDED_STALE`를 남기므로
종료된 Run만 지운다. 삭제로 남은 행은 기존 삭제 Worker가 지운다. 만료·소비된 grant 행은 Core처럼 삭제 때까지 둔다.
정상 종료한 spool은 빈 Run directory도 지운다.

## 증적

- [Main 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_worker_test.go): API Main과
  Worker Main을 같은 test DB에 띄워 접수된 Run이 제출 → API에서 원본 1회 다운로드(두 번째는 404) → poll → 검증·발행 →
  ACK까지 가는 것, ready와 정상 종료. Compute는 test용 TLS server다. 같은 파일에 staging·ACK 정리 조건.
- [drain unit test](../internal/bootstrap/normalization_worker_test.go): 종료 신호가 진행 중 tick을 끊지 않는 것,
  drain 예산 뒤 취소, 새 claim 없음.
- [spool 정리 test](../internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace/result_sweep_test.go):
  잠긴 copy와 다른 이름의 파일은 남는다.
- 설정 거절 test.

2026-12-19 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17) 결과:

- gofmt, `go vet ./...`, import boundary test, 문서 링크 검사 통과. `bootstrap`·`config`·`tradingrecord`는
  `GOOS=linux go vet`도 통과했다.
- 전체 `go test -count=1`은 package 묶음 다섯 개로 나눠 병렬 실행했다. test 10건이 실패했다: Main·listener 실행,
  DB identity·fixture 준비 확인, 시간에 민감한 poll·삭제 Worker·Book 생성 test다. 실패한 test만 다시 실행해 모두
  통과했다. 이 변경의 새 test는 전체 실행에서 통과했다.
- `-race`는 로컬에서 test binary가 시작하지 못해(`0xc0000139`) **미실행**이다. CI 결과로 확인한다.

## 서비스 E2E

[integration#93](https://github.com/refinvest-dev/integration/pull/93)의 `normalization-worker` 모드([설계·범위](https://github.com/refinvest-dev/integration/blob/2c6a75cb35441887b171ea8fa434e0e5d87ad9d2/docs/normalization-worker-main-e2e.md),
[실행 증적](https://github.com/refinvest-dev/integration/blob/2c6a75cb35441887b171ea8fa434e0e5d87ad9d2/evidence/normalization-worker-main/2026-12-19-service-e2e.json))다. Core Main 중계 → Go API → Go Worker → 실제 Compute(fixture CA의 TLS)를 띄웠고,
Go `46b44ec`, Context `0054ec2`, Compute `a1c3e52`를 썼다. 2026-12-19 로컬 Windows에서 시나리오 5개가 통과했다.

- Go Worker가 없으면 접수한 Run은 `PENDING`으로 남는다.
- Worker 시작 전과 실행 중에 접수한 Run이 각각 `ACCEPTED`·`PUBLISHED`, LedgerRevision 1개, ACK `ACKNOWLEDGED`까지 갔다.
  Compute는 원본 두 개를 Go API의 grant로 각각 한 번 내려받았다.
- 발행한 Run의 staging 행과 spool 파일이 지워졌고 `/readyz`는 `200`이었다.

Core의 정규화 scheduler는 core-api#206의 설정으로 끈 구성(`1aef762`, 병합 `449db38`과 같은 tree)과 설정 추가 전
Core(`fca3440`, `refinvest.compute.enabled=false`)를 모두 확인했다. Core와 Go의 Raw 저장소·키는 분리했다.
integration의 CI는 이 E2E를 실행하지 않으므로 증적은 로컬 실행뿐이다.

## 확인하지 않은 것

- 서비스 흐름의 종료 drain, 재시작, lease 만료·재시도, Compute 실패·grant 갱신, 삭제와의 겹침, 중복 Worker. Windows의
  강제 종료는 graceful drain 증거가 아니다.
- Core scheduler와 Go Worker를 함께 켠 구성의 경합, 진행 중 Core Run의 인계.
- 발행한 Ledger 값의 정확성(record 생성만 확인), ACK 뒤 Compute의 payload purge.
- 승인된 release·pin catalog(합성 catalog를 썼다), 운영 TLS·secret 배포와 artifact host 설정, Linux CI의 서비스 E2E.
- NWR-A25의 runtime 삭제는 기존 삭제 Worker 구현이며 이번에 다시 확인하지 않았다.
- NWR-A26의 upload·독립 copy 정리는 기존 업로드 복구 Worker 범위다. 여기서는 수신 spool만 다룬다.
- NWR-A27의 join 실패와 단계별 중단 주입. 실행 중 tick의 drain·취소만 확인했다.
- NWR-A28의 cutover와 log·metric 유출 검사. metric은 추가하지 않았다.
- queue 지연·lease loss·UNKNOWN 수 같은 관측 항목(W10)은 로그 code 외에 없다.
- timeout·lease·batch 값과 큰 결과의 처리 시간 측정.
