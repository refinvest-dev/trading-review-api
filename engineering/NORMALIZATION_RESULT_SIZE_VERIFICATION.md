# Normalization 결과 크기 한도 측정

[결과 V2 설계](../docs/design/normalization-worker/result-v2-supplement.md)의 수용 조건 `NV2-A16`과 열린 결정 7을 위한
측정이다(2026-12-21). 첫 측정에서 참조 검사 SQL의 시간이 문제로 확인돼 네 검사를 바꾸고 같은 날 다시 쟀다.
2026-12-22에는 [보충 행의 항목 한도를 8 MiB로 올리고](#보충-행-한도-8-mib) 9,844건까지 쟀으며, 남겼던 세 검사도
바꾸고 다시 쟀다. **바꾼 production code는 참조 검사 SQL과 이 한도 하나이며 운영 설정은 바꾸지 않았고 V2를 켜지
않았다.** 로컬 한 대에서 잰 값이며 운영 성능이나 수용 판정이 아니다.

## 결론

- [참조 검사 네 개를 바꿨다](#참조-검사를-바꾼-뒤). join 없이 정렬과 집합 연산만 써서 staged 행의 planner 통계와 설정에
  기대지 않는다. 네 검사의 합계는 allocation 6,512건에서 2.7초, 13,700건에서 5.0초다. 거절 판정은 바꾸기 전과 같았다.
- allocation 6,512건짜리 V2 결과의 검증은 601초에서 18초가 됐고, lease 15분 안에 끝나지 않던 137개 ReviewUnit·13,700건은
  tick 96초에 발행됐다. 다시 잰 여섯 실행은 모두 result lease 기본값의 90% 안이었다.
- [남겼던 검사 세 개도 바꿨다](#남은-세-검사를-바꾼-뒤)(`evidence.matches`, `evidence.allocationRecord`,
  `supplement.summaryExplained`). 통계가 없는 조건에서 50 MiB 안의 가장 큰 모양(2,800×4, 4,700×2)까지 세 검사가 각각
  0.1초 안팎이고, V2 2,800×4의 검증은 172초에서 7초가 됐다. 거절 판정은 바꾸기 전과 같았다.
- **`evidence.issues`는 issue가 많으면 통계가 없을 때 제곱으로 늘어난다.** 측정 입력에는 issue가 거의 없어 앞의 측정에
  드러나지 않았다. 만든 stage에서 8,000건에 19초였다. [남은 검사](#남은-검사)를 고치기 전에는 참조 검사 시간이 모든
  모양에서 크기에 비례한다고 할 수 없다.
- ReviewUnit 하나의 allocation은 V1·V2 모두 9,844건까지다. 2026-12-21에는 보충 행 한도 때문에 V2가 6,512건까지였고,
  [보충 행의 항목 한도를 8 MiB로 올려](#보충-행-한도-8-mib) 차이를 없앴다.
- 첫 측정 당시에는 tick이 lease를 넘기면 아무것도 기록되지 않아 재시도 횟수·시간 한도가 적용되지 않았다.
  [이후 수정](NORMALIZATION_RESULT_VERIFICATION.md#후속-lease-안에-끝나지-않는-결과)으로 lease의 90%에서 취소하고 재시도 예산에 기록한다.

## 보충 행 한도 8 MiB

2026-12-22에 `ANALYTICS_INPUT_SUPPLEMENT_ROWS`의 한 행에만 적용하는 항목 한도를 4 MiB에서 8 MiB로 올렸다. ReviewUnit을
비롯한 다른 항목의 4 MiB, token·문자열·depth 한도, `maxAcceptedPayloadBytes` 52,428,800은 바꾸지 않았다.

이유는 V1으로 처리되던 한 포지션이 V2에서 한도에 걸리지 않게 하기 위해서다. Context의
[V2 켜기 조건](https://github.com/refinvest-dev/context/blob/6cb10b753baa4071a29981e3bdcb793b26d75a46/docs/TRADING_REVIEW_NORMALIZATION_V2_ADMISSION_POLICY.md#켜기-조건) 6은 V1에서 처리하던 ReviewUnit 규모를 V2에서 거절하지 않는 것이다
(ADR-104). 작업을 시작할 때 [context#116](https://github.com/refinvest-dev/context/pull/116)은 merge 전이었고 작업 중에
merge(`6cb10b7`, 2026-12-21T16:38:33Z)돼 채택됐다. Context는 한도의 수치를 정하지 않는다.

### 실행 결과

[환경](#환경)과 같은 장비, Go 1.27.4다. source는 `56edcdb`에 이 변경을 적용한 tree다. PostgreSQL 17.6은 새로 만든
loopback cluster의 `refinvest_integration`(기본 설정)을 썼다. Compute는 `4da0c9a`이며 `a1c3e52`와의 `src` 차이는
`analytics_input.py`뿐이다. 다른 작업 부하는 통제하지 않았다.

parser만 실행한 경계다(`TestNormalizationResultSizeParser`).

| ReviewUnit 1개의 allocation | payload byte (V1 / V2) | ReviewUnit 크기 | V2 보충 행 크기 | V1 | V2 |
|---|---|---|---|---|---|
| 6,512 | 19,848,532 / 24,368,642 | 2,774,811 | 4,193,969 | 통과 | 통과 |
| 6,513 | 19,851,578 / 24,372,382 | 2,775,237 | 4,194,613 | 통과 | 통과(전에는 거절) |
| 9,844 | 29,997,805 / 36,830,323 | 4,194,243 | 6,339,777 | 통과 | 통과 |
| 9,845 | 30,000,851 / 36,834,063 | 4,194,669 | 6,340,421 | 거절 | 거절 |

- 9,844건의 V2는 8 MiB의 76%, token 2,333,903개(한도의 47%), payload 50 MiB의 70%다.
- 9,845건의 V2에서 걸리는 것은 ReviewUnit 4 MiB다. 보충 행은 8 MiB 안이다.
- 두 항목 한도의 경계(정확히 한도는 통과, 1 byte 초과는 거절)는
  [parser test](../internal/modules/tradingrecord/normalization/internal/adapter/compute/result_reader_test.go)가
  보충 행, 보충 `schemaVersion`, ReviewUnit, record로 고정한다.

수신부터 ACK outbox까지다(`TestNormalizationResultSizePublication`, 기본 planner, ms, `1차 / 2차`). 열두 실행 모두
`PUBLISHED`·`ACCEPTED`였고 ReviewUnit·allocation·보충 행 수를 확인했다.

| unit × allocation | 쌍 | tick | stage | verify | publishTx | bookLock |
|---|---|---|---|---|---|---|
| 1×6513 | V1 | 14,775 / 15,873 | 6,786 / 7,661 | 4,924 / 5,219 | 2,709 / 2,679 | 2,708 / 2,677 |
| 1×6513 | V2 | 17,385 / 17,540 | 8,051 / 7,744 | 6,394 / 6,294 | 2,593 / 3,097 | 2,592 / 3,095 |
| 1×8192 | V1 | 15,487 / 32,915 | 5,294 / 8,320 | 6,221 / 17,738 | 3,679 / 6,497 | 3,678 / 6,492 |
| 1×8192 | V2 | 22,615 / 38,788 | 11,503 / 13,527 | 7,267 / 15,557 | 2,857 / 8,183 | 2,856 / 8,181 |
| 1×9844 | V1 | 16,692 / 22,905 | 6,187 / 10,015 | 7,039 / 8,725 | 2,926 / 3,716 | 2,924 / 3,715 |
| 1×9844 | V2 | 20,976 / 25,672 | 6,410 / 9,971 | 10,243 / 10,981 | 3,768 / 4,357 | 3,767 / 4,355 |

- V2 검증에서 가장 긴 검사는 `evidence.allocationRecord`(2.5~6.9초)였다. V1에도 있는 검사이며
  [그때 남긴 검사](#그때-남긴-검사)의 하나다. 이후에 바꿨고 [9,844건을 다시 쟀다](#9844건)(아래 값은 바꾸기 전 SQL).
- 통계를 만들지 못하게 한 1×9844 V2의 stage(`TestNormalizationResultSizeStagedChecks`)에서 검사 13개의 합계는 nested loop를
  켜면 7.4초(`evidence.allocationRecord` 5.6초), 끄면 2.0초다.
- 가장 긴 tick은 38.8초로 기본 lease의 90%(13분 30초) 안이다.
- 같은 모양도 실행마다 두 배 넘게 흔들렸다(1×8192). 2026-12-21의 6,512건(V2 tick 49초)보다 짧은 이유는 확인하지 않았으며
  두 날의 값을 서로 비교하지 않는다.
- 1×9845는 V1과 V2 모두 5번 시도한 뒤 `TERMINAL_FAILURE`, Session `PROCESSING_FAILED`,
  `TEMPORARY_DEPENDENCY_FAILURE`, `retryable=false`, `userAction=WAIT_FOR_RECOVERY`로 끝났다
  (`TestNormalizationResultSizeBeyondLimit`).

로컬 `go build ./cmd/...`, `go vet ./...`, `internal/architecture` test는 통과했다. PostgreSQL을 붙인 `go test ./...`는
여섯 package의 test 14개가 loopback listen(`os_error 10014`)과 DB 연결·fixture 준비에서 실패했고, 실패한 test만 다시 실행해
각각 한 번 이상 통과를 확인했다. `bootstrap`의 runtime listen 실패는 변경 전 `56edcdb`에서도 났다. 한 번에 모두 통과한
전체 실행은 없으며 `-race`와 Linux는 실행하지 않았다.

### 남는 차이

- allocation당 증가량은 측정에서 ReviewUnit 426, 보충 행 644 byte로 1.5배다. Compute의 code는 allocation마다 근거를 체결·
  수수료·손익 3개로 만들고 금액 문자열은 두 항목에 함께 들어가므로, ReviewUnit이 4 MiB 안이면 보충 행은 8 MiB 안일 것으로
  읽었다. 생성 입력과 다른 모양은 실행하지 않았다.
- `maxAcceptedPayloadBytes`는 결과 전체의 한도라 그대로 차이가 있다. ReviewUnit 여러 개의 allocation 합계가 약
  14,000~17,200건이면 V1은 50 MiB 안이고 V2는 넘는다(1×9844의 allocation당 byte로 계산한 외삽, 실행하지 않았다).
  ADR-104의 조건은 ReviewUnit 규모이며, 이 차이를 받아들일지는 켜기 전에 판단한다.
- [남은 검사](#남은-검사)는 issue 수에 따르는 것이라 이 한도와는 다른 문제지만, V2를 켜기 전에 함께 판단한다. V1에도
  있는 검사다.

## 환경

| 항목 | 값 |
|---|---|
| OS·장비 | Windows 11 Home 10.0.26300, i5-1340P(12C/16T), RAM 15.6 GB |
| Go | 1.27.4. 첫 측정의 source는 `9f638a8`(`60ac825`와 production code가 같다). 다시 잰 source는 [아래](#참조-검사를-바꾼-뒤) |
| PostgreSQL | 17.6, 측정용으로 만든 loopback cluster의 `refinvest_integration`. 기본 설정(`shared_buffers` 128MB, `work_mem` 4MB, `jit` on, `fsync` on) |
| Compute | `a1c3e52`의 Python을 `-B`로 실행해 입력에서 결과 byte를 생성. HTTP는 test의 로컬 TLS fake |
| 조건 | 측정 test는 하나씩 실행. 따로 적지 않으면 한 번씩 측정. 같은 장비의 다른 작업 부하는 통제하지 않았다 |

## 재현

측정 test는 [`normalization_size_measure_test.go`](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_size_measure_test.go),
입력 생성은 [`generate_sized_import.py`](../internal/modules/tradingrecord/tests/integration/importcreate/testdata/generate_sized_import.py)다.
`TRADING_REVIEW_MEASURE_NORMALIZATION_SIZE=1`이 없으면 모두 skip한다.

```text
TRADING_REVIEW_MEASURE_NORMALIZATION_SIZE=1
TRADING_REVIEW_TEST_DATABASE_URL=<loopback refinvest_integration>
TRADING_REVIEW_COMPUTE_DIR=<Compute checkout>
TRADING_REVIEW_MEASURE_SHAPES=1x1000,100x10        # <ReviewUnit 수>x<unit당 allocation 수>, 간격·손실은 1000x2@600:alternate|all

go test -count=1 -timeout=60m -v -run <test> ./internal/modules/tradingrecord/tests/integration/importcreate/
```

| test | 재는 것 | 추가 입력 |
|---|---|---|
| `TestNormalizationResultSizeParser` | byte, token, 항목 크기, parse 시간. DB 불필요 | |
| `TestNormalizationResultSizePublication` | 현재 code로 수신부터 발행까지의 구간별 시간과 검사별 시간 | `..._ROUNDS`, `..._VERSIONS`, `..._NESTLOOP=off` |
| `TestNormalizationResultSizePlans` | staged 통계가 없을 때와 있을 때의 검사 시간·실행 계획 | `..._VARIANTS`, `..._PLAN_TEXT=1` |
| `TestNormalizationResultSizeStagedChecks` | 통계가 없는 남은 stage에서 검사별 시간(nested loop 켬·끔)과 page 조회 | `..._STAGE_BUDGET=600s`, `..._CHECK`, `..._NESTLOOP=off`, `..._PLAN_TEXT=1` |
| `TestNormalizationResultSizeBeyondLimit` | 항목 한도를 넘을 때 종료까지의 동작 | |
| `TestNormalizationResultSizeBeyondLease` | tick이 lease를 넘을 때의 동작 | `..._LEASE=10s` |

생성 입력은 unit마다 long 포지션 하나다. 1 수량 매수를 (allocation − 1)번 하고 마지막에 한 번에 판다. 체결마다
수수료가 있고 시각이 다르다. 실제 자료의 분포를 재현한 것은 아니다. 발행 test의 schema에는 Core V5·V7·V23의 조회
index를 더했다.

## 현재 설정된 한도

| 한도 | 값 | 위치 |
|---|---|---|
| 항목 하나(ReviewUnit 등 보충 행 외) | 4 MiB. 값마다 (이름 길이+1)+(값 길이+1)을 더한 크기 | Go parser 상수 |
| V2 보충 행 하나 | 8 MiB, 같은 계산. 2026-12-22 전에는 4 MiB | Go parser 상수 |
| token 수, 문자열, depth | 5,000,000 / 1 MiB / 64 | Go parser 상수 |
| `maxAcceptedPayloadBytes` | 필수 시작 설정. integration 값 52,428,800. Run의 delivery 정책에 고정 | API 설정 |
| result lease(= result tick의 deadline) | 기본 15분, request timeout의 45배 이상 | Worker 설정 |
| 재시도 | 5회, 30분, 2초~1분, full jitter | Run에 고정 |

## parser 한도

아래는 보충 행 한도가 4 MiB일 때(2026-12-21)의 값이다. 지금 값은 [보충 행 한도 8 MiB](#보충-행-한도-8-mib)를 따른다.

| ReviewUnit 1개의 allocation | V1 | V2 |
|---|---|---|
| 6,512 | 통과(19.8 MB) | 통과(24.4 MB, 보충 행 4,193,969) |
| 6,513 | 통과 | 거절(보충 행 4,194,613) |
| 9,844 | 통과(30.0 MB, unit 4,194,243) | 거절 |
| 9,845 | 거절(unit 4,194,669) | 거절 |

- 항목 크기는 allocation당 ReviewUnit 426, 보충 행 644 byte씩 는다.
- payload는 allocation당 V1 약 3.0~3.1 KB, V2 약 3.7~3.8 KB다. 50 MiB는 V1 약 17,000건, V2 약 13,900건이다(외삽).
- 50 MiB 안에서는 token 한도에 먼저 닿지 않는다. 6,512건의 V2가 154만 token이다.
- parse는 6,512건에서 약 0.15초, parse와 canonical 계산까지 약 0.6초다.

## 참조 검사를 바꾼 뒤

### 바꾼 SQL

| 검사 | 제곱이 되던 이유 | 바꾼 형태 |
|---|---|---|
| `evidence.recordSnapshot` | 통계가 없는 join의 nested loop | record의 snapshot ID에서 snapshot ID를 `EXCEPT` |
| `supplement.unitEvidence` | 근거 행마다 ReviewUnit jsonb 전체를 다시 풂 | unit의 `instrumentId`를 한 번만 읽어 붙이고 record의 (ID, instrument)를 `EXCEPT` |
| `supplement.threeRecords` | 비교마다 allocation 배열을 다시 펼침, pair마다 상관 subquery | allocation의 짝과 record를 정렬로 붙이고, 유형 셋이 맞는 집합을 `EXCEPT` |
| `supplement.currencies` | record join의 nested loop | record를 정렬로 붙이고, 손익 통화와 Run의 instrument 조건을 `EXCEPT` |

join 자리에는 두 쪽을 `UNION ALL`로 합치고 key로 정렬해 값을 옮기는 window 함수를 쓴다(`supplement.go`의 `carried`).
정렬이므로 시간은 행 수의 n log n으로 는다. join이 없으니 nested loop를 고를 여지가 없고 `ANALYZE`나 `enable_nestloop`가
필요 없다. `threeRecords`의 짝짓기는 보충 allocation ID가 유일하다는 것, 곧 앞의 중복 검사가 통과했다는 것을 전제한다.

### 거절 확인

로컬 PostgreSQL 17.6에서 실행했다.

- 결과 V2의 [수신 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_result_v2_test.go):
  정본 `invalidCases` 5개와 행·참조 규칙별 거절, 고정한 `settlementAsset` 비교가 통과했다.
- [저장 행 참조 검사 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_reference_checks_test.go):
  검증을 마친 stage의 행을 직접 바꿔 분기별 판정 41개를 확인한다. 40개는 바꾸기 전 SQL에서 먼저 통과시켰고, 1개는 아래
  비교에서 찾아 더했다.
- commit하지 않은 임시 test로 무작위 stage 6,000개에서 네 검사의 옛 SQL과 새 SQL을 비교했다. 판정이 모두 같았다(검사별
  거절 2,063~2,623개, 나머지는 통과). 이 비교에서 근거 배열이 없는 allocation이 SQL 오류를 내던 첫 구현을 찾아 고쳤다.

`NV2-A08`의 "hash를 다시 맞춘 결과"를 수신 경로로 만들어 보낸 것은 아니다. 보충 참조 검사는 section hash보다 먼저
판정하며, 새 test는 저장 행을 직접 바꿔 hash와 무관하게 검사만 확인한다.

### 수신·검증·발행 시간

첫 측정과 같은 조건(기본 planner, ms)이며 `60ac825`의 production code에 새 SQL을 적용한 tree에서 쟀다. 모두
`PUBLISHED`·`ACCEPTED`였고 행 수를 확인했다. 마지막 열은 첫 측정의 `verify`다.

| unit × allocation | 쌍 | tick | stage | verify | publishTx | bookLock | 바꾸기 전 verify |
|---|---|---|---|---|---|---|---|
| 1×6512 | V1 | 43,631 | 20,596 | 14,499 | 7,264 | 7,259 | 29,039 |
| 1×6512 | V2 | 49,451 | 22,257 | 18,034 | 7,765 | 7,761 | 601,005 |
| 137×100 | V1 | 88,316 | 45,316 | 23,959 | 17,626 | 17,622 | 59,700(`enable_nestloop=off`) |
| 137×100 | V2 | 95,610 | 48,250 | 24,120 | 20,324 | 20,316 | 900초 초과 |
| 1000×4 | V1 | 44,120 | 11,275 | 28,668 | 3,273 | 3,268 | 19,855 |
| 1000×4 | V2 | 46,138 | 10,296 | 31,144 | 3,956 | 3,953 | 194,368 |

바꾼 네 검사의 시간(ms)이다. V1에는 첫 번째만 적용된다.

| 검사 | 1×6512 V1 | 1×6512 V2 | 137×100 V2 | 1000×4 V2 | 바꾸기 전 |
|---|---|---|---|---|---|
| `evidence.recordSnapshot` | 736 | 616 | 1,371 | 307 | 1×6512 22.9초 |
| `supplement.unitEvidence` | — | 111 | 198 | 68 | 1×6512 382초 |
| `supplement.threeRecords` | — | 1,252 | 2,439 | 458 | 1×6512 215초 |
| `supplement.currencies` | — | 685 | 1,037 | 265 | 40×100 99초 |

- 발행 문장은 바꾸지 않았다. 이 실행의 Book 잠금은 6,512건에서 7.3~7.8초, 13,700건에서 18~20초로 첫 측정보다 길었다.
- 같은 모양도 실행마다 흔들린다. [그때 남긴 검사](#그때-남긴-검사)에서 연달아 잰 1×6512 V1은 `verify` 9.6초, `publishTx` 4.4초였다.
- 통계를 만들지 못하게 한 남은 stage에서 검사 13개의 합계는 다음과 같다. 바꾼 네 검사의 시간은 nested loop를 켜고 끈
  두 실행에서 비슷하고, 차이는 [그때 남긴 검사](#그때-남긴-검사)에서 난다.

| unit × allocation (V2) | nested loop 켬 | 끔 |
|---|---|---|
| 1×6512 | 7.6초 | 2.5초 |
| 137×100 | 39.0초 | 7.2초 |
| 1000×4 | 20.3초 | 15.3초 |

### 그때 남긴 검사

2026-12-21 시점의 값이다. 세 검사는 [이후에 바꿨다](#남은-세-검사를-바꾼-뒤).

바꾸지 않은 세 검사는 staged 행에 통계가 없으면 nested loop를 고른다. 통계만 바꿔 같은 stage에 두 번 실행했다
(`TestNormalizationResultSizePlans`, autovacuum off, 앞은 통계 없음, 뒤는 `ANALYZE` 뒤, ms).

| unit × allocation | 쌍 | `evidence.matches` | `evidence.allocationRecord` | `supplement.summaryExplained` | 통계 없는 `verify` |
|---|---|---|---|---|---|
| 500×4 | V1 | 3,699 / 23 | 515 / 29 | — | 6,731 |
| 500×4 | V2 | 3,485 / 20 | 458 / 27 | 75 / 84 | 7,790 |
| 1000×4 | V1 | 18,271 / 43 | 1,809 / 45 | — | 27,710 |
| 1000×4 | V2 | 5,323 / 14 | 675 / 17 | 115 / 94 | 12,117 |
| 2000×4 | V1 | 47,841 / 69 | 7,764 / 97 | — | 62,056 |
| 2000×4 | V2 | 47,733 / 82 | 7,410 / 94 | 79,716 / 877 | 131,084 |

- 이 검사들은 바꾸기 전 code의 실행에서는 빨랐던 경우가 있다. 앞의 17초짜리 검사가 도는 동안 autovacuum의 `ANALYZE`가
  끼었고, 그 검사가 빨라지면서 통계 없이 실행되는 것으로 본다. autovacuum 실행을 직접 관찰하지는 않았으며 위 `ANALYZE`
  전후 비교가 근거다. 같은 환경에서 연달아 잰 V1은 다음과 같다(`main`의 `e4a06fe`와 그 위의 새 SQL, ms).

| unit × allocation (V1) | SQL | tick | verify | `recordSnapshot` | `allocationRecord` | `matches` |
|---|---|---|---|---|---|---|
| 1×6512 | 전 | 42,420 | 20,909 | 16,390 | 97 | 2 |
| 1×6512 | 후 | 26,230 | 9,575 | 457 | 4,726 | 17 |
| 1000×4 | 전 | 33,841 | 25,110 | 17,155 | 50 | 282 |
| 1000×4 | 후 | 38,143 | 26,621 | 302 | 1,698 | 16,694 |

  배포 값인 V1의 1000×4 검증 시간은 나아지지 않았다.
- 50 MiB 안에는 ReviewUnit이 2,000개보다 많은 모양도 들어간다. 그 크기는 재지 않았다. 제곱으로 늘면 lease의 90%를 넘을
  수 있다는 것은 외삽이다.
- 고치는 방법은 같은 방식의 SQL 교체이거나 staging 뒤의 `ANALYZE`다. `evidence.matches`는 행마다 상관 subquery를 돌아
  nested loop 설정으로는 줄지 않는다. `ANALYZE`는 정규화 Worker의 DB 권한을 확인해야 한다. 이 변경의 범위가 아니다.

## 남은 세 검사를 바꾼 뒤

2026-12-22, 같은 장비에서 새로 만든 loopback PostgreSQL 17.6(기본 설정)과 Compute `a1c3e52`로 쟀다. `바꾸기 전`은
`main`의 `266c2d0`, `바꾼 뒤`는 그 위에 새 SQL을 적용한 tree다.

### 바꾼 SQL

| 검사 | 제곱이 되던 이유 | 바꾼 형태 |
|---|---|---|
| `evidence.matches` | match마다 상관 subquery | match가 적은 record ID와 unit ID에서 저장된 ID를 `EXCEPT` |
| `evidence.allocationRecord` | allocation과 record join의 nested loop | allocation의 record ID에서 record ID를 `EXCEPT`. unit·ID 조건은 join 없이 확인 |
| `supplement.summaryExplained` | record join의 nested loop, 설명 행을 찾는 상관 subquery | 보충 행의 (record, unit) 쌍에서 match·issue가 적은 쌍을 `EXCEPT`하고 position summary ID와 `INTERSECT` |

issue의 `candidateReviewUnitIds`는 형식을 확인하는 곳이 없어, 새 SQL도 기존 `jsonb_exists`처럼 배열의 문자열, 문자열
하나, object의 key를 unit으로 본다.

### 거절 확인

- 결과 V2 [수신 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_result_v2_test.go)의
  정본 `invalidCases` 5개, 행·참조 규칙별 거절, 고정한 `settlementAsset` 비교가 통과했다.
- [저장 행 참조 검사 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_reference_checks_test.go)에
  match, allocation의 record, position summary의 설명 분기 37개를 더해 78개가 됐다. 78개 모두 SQL을 바꾸기 전에 먼저
  통과했고 바꾼 뒤에도 통과했다.
- commit하지 않은 임시 test로 무작위 stage 6,000개에서 세 검사의 옛 SQL과 새 SQL을 비교했다. 판정이 모두 같았다(거절:
  `allocationRecord` 2,386, `matches` 2,101, `summaryExplained` 2,079). match의 후보가 배열이 아닌 stage는 staging이
  거절하므로 비교에 넣지 않았다.

### 통계가 없는 조건

`TestNormalizationResultSizePlans`(autovacuum off, `ANALYZE` 전, ms). 화살표 왼쪽이 바꾸기 전, 오른쪽이 바꾼 뒤다.
`verify`는 Go 재계산과 page 조회를 포함해 실행마다 흔들린다.

| unit × allocation | 쌍 | `evidence.matches` | `evidence.allocationRecord` | `supplement.summaryExplained` | 통계 없는 `verify` |
|---|---|---|---|---|---|
| 500×4 | V1 | 1,797 → 7 | 247 → 8 | — | 3,761 → 1,437 |
| 500×4 | V2 | 1,762 → 5 | 244 → 12 | 48 → 13 | 3,809 → 1,986 |
| 1000×4 | V1 | 8,068 → 14 | 1,207 → 22 | — | 12,765 → 4,363 |
| 1000×4 | V2 | 7,377 → 8 | 1,001 → 18 | 183 → 25 | 14,485 → 5,601 |
| 2000×4 | V1 | 22,150 → 18 | 4,008 → 32 | — | 29,537 → 3,691 |
| 2000×4 | V2 | 20,207 → 21 | 4,018 → 31 | 33,567 → 51 | 62,553 → 6,098 |
| 2800×4 | V1 | 124,894 → 25 | 7,913 → 50 | — | 134,791 → 5,052 |
| 2800×4 | V2 | 99,004 → 24 | 7,975 → 47 | 59,403 → 62 | 171,978 → 7,238 |
| 3000×4 | V1 | 124,344 → 28 | 8,835 → 53 | — | 131,627 → 5,477 |
| 4700×2 | V1 | — → 72 | — → 55 | — | — → 5,463 |
| 4700×2 | V2 | — → 57 | — → 51 | — → 78 | — → 7,144 |

`ANALYZE` 뒤의 값은 바꾼 뒤에도 세 검사 모두 0.16초 이내다. 4700×2는 바꾸기 전 SQL로 재지 않았다.

통계를 만들지 못하게 한 남은 stage에서 V2 검사 13개의 합계다(`TestNormalizationResultSizeStagedChecks`).

| unit × allocation (V2) | nested loop 켬 | 끔 |
|---|---|---|
| 1×6512 | 1.4초 | 1.5초 |
| 137×100 | 2.0초 | 2.3초 |
| 1000×4 | 0.6초 | 0.7초 |
| 2000×4 | 1.4초 | 1.6초 |
| 2800×4 | 2.0초 | 2.2초 |
| 4700×2 | 1.5초 | 2.0초 |

### 수신·검증·발행 시간

`TestNormalizationResultSizePublication`(autovacuum 켬, 한 번씩, ms). 모두 `PUBLISHED`·`ACCEPTED`였고 행 수를 확인했다.
바꾸기 전 실행은 autovacuum의 `ANALYZE`가 끼는 시점에 따라 크게 흔들린다(2000×4 V2는 `matches`가 0.8초였다).

| unit × allocation | 쌍 | payload(byte) | tick | verify | bookLock | 바꾸기 전 tick / verify |
|---|---|---|---|---|---|---|
| 1000×4 | V1 | 15,419,372 | 11,717 | 4,177 | 1,785 | 20,233 / 12,628 |
| 1000×4 | V2 | 18,450,896 | 14,873 | 5,460 | 2,350 | 26,879 / 14,602 |
| 2000×4 | V1 | 30,830,377 | 20,076 | 4,104 | 3,664 | 57,002 / 18,495 |
| 2000×4 | V2 | 36,892,901 | 22,455 | 5,277 | 3,721 | 35,767 / 7,110 |
| 2800×4 | V1 | 43,160,384 | 25,865 | 5,379 | 4,928 | — |
| 2800×4 | V2 | 51,647,708 | 29,900 | 7,413 | 5,286 | — |
| 3000×4 | V1 | 46,243,384 | 29,325 | 5,688 | 5,850 | — |
| 4700×2 | V1 | 43,807,677 | 25,872 | 5,624 | 4,491 | — |
| 4700×2 | V2 | 51,530,301 | 32,226 | 8,287 | 5,606 | — |

3000×4 V2(55,336,908 byte)와 6000×2 V1·V2는 `maxAcceptedPayloadBytes`를 넘어 `RESULT_PAYLOAD_LIMIT_EXCEEDED`로
끝났다.

### 9,844건

보충 행 한도 8 MiB가 들어온 `b4e2be8` 위에 새 SQL을 적용한 tree에서 1×9,844를 다시 쟀다. 통계가 없는 V2 stage의 검사
13개 합계는 nested loop를 켜면 1.9초, 끄면 1.9초이고 `evidence.allocationRecord`는 0.1초 안팎이다(바꾸기 전 7.4초와
2.0초, 켠 쪽의 `allocationRecord` 5.6초). 수신부터 발행까지는 V1 tick 19.9초·18.9초(검증 3.6초), V2 tick 21.4초·24.5초
(검증 5.9초·6.9초)였다. V2의 두 번째 실행은 DB 접속 준비가 한 번 실패해 따로 다시 잰 값이다.

### 남은 검사

`evidence.issues`는 바꾸지 않은 `evidence.matches`와 같은 상관 subquery 형태다. 측정 입력은 match가 unit마다 있지만
issue가 거의 없어 harness에는 드러나지 않았다. issue·record·ReviewUnit을 n개씩 넣은 stage를 `psql`로 만들어 그 검사만
실행했다(autovacuum off).

| n | 통계 없음 | `ANALYZE` 뒤 |
|---|---|---|
| 500 | 0.09초 | — |
| 1,000 | 0.34초 | — |
| 2,000 | 1.3초 | — |
| 4,000 | 3.9초 | 0.06초 |
| 8,000 | 19초 | 0.09초 |

실제 자료의 issue 수는 확인하지 않았다. V1과 V2 모두 실행하는 검사다. 이 변경의 범위가 아니어서 바꾸지 않았다.

## 첫 측정: 바꾸기 전의 수신·검증·발행 시간

기본 planner, ms. `stage`는 staging, `verify`는 저장 행 재검증과 참조 검사, `publishTx`는 발행 transaction,
`bookLock`은 Book `FOR UPDATE`부터 commit까지다. 모두 `PUBLISHED`·`ACCEPTED`였고 행 수를 확인했다.

| unit × allocation | 쌍 | tick | stage | verify | publishTx | bookLock |
|---|---|---|---|---|---|---|
| 1×500 | V1 | 4,002 | 1,759 | 1,117 | 769 | 764 |
| 1×500 | V2 | 7,672 | 1,971 | 4,526 | 734 | 729 |
| 1×1000 | V1 | 8,012 | 3,524 | 2,620 | 1,396 | 1,390 |
| 1×1000 | V2 | 10,417 | 1,247 | 7,339 | 1,509 | 1,504 |
| 1×2000 | V1 | 7,156 | 2,731 | 3,108 | 1,108 | 1,106 |
| 1×2000 | V2 | 26,941 | 2,832 | 22,786 | 1,089 | 1,087 |
| 1×4000 | V1 | 17,695 | 5,059 | 10,596 | 1,766 | 1,765 |
| 1×4000 | V2 | 78,737 | 5,327 | 71,276 | 1,820 | 1,819 |
| 1×6512 | V1 | 52,573 | 16,610 | 29,039 | 5,807 | 5,805 |
| 1×6512 | V2 | 622,707 | 17,796 | 601,005 | 2,571 | 2,569 |
| 40×100 | V1 | 38,436 | 10,269 | 23,571 | 3,740 | 3,737 |
| 40×100 | V2 | 226,616 | 11,425 | 210,653 | 3,660 | 3,655 |
| 1000×4 | V1 | 39,136 | 13,865 | 19,855 | 4,423 | 4,415 |
| 1000×4 | V2 | 212,340 | 14,730 | 194,368 | 1,945 | 1,943 |

- V2와 V1의 차이는 거의 전부 `verify`다. staging과 발행 문장은 크기에 비례하고 발행 transaction과 Book 잠금은 V1과
  V2가 비슷하다. 표의 범위(6,512건 이하)에서 Book 잠금은 6초 이내였다. 아래 `enable_nestloop=off` 실행의
  137×100 V1(13,700건)은 `publishTx`와 `bookLock`이 14.3초였다.
- staged 행은 방금 넣은 것이라 planner 통계가 없다. 실행 중 autovacuum의 analyze가 끼면 시간이 크게 달라져, 같은 모양도
  실행 순서에 따라 값이 흔들린다(1×2000 V1이 다른 실행에서는 3.5초였다).

### 느린 검사

| 검사 | 적용 | 대표 시간 | 원인(1×1000의 `EXPLAIN ANALYZE`) |
|---|---|---|---|
| `evidence.recordSnapshot` | V1·V2 | 1×6512 22.9초 | 통계가 없으면 record와 snapshot의 nested loop. 약 150만 행을 버린다. |
| `supplement.unitEvidence` | V2 | 1×4000 54.7초, 1×6512 382초 | 근거 행마다 ReviewUnit jsonb 전체를 다시 푼다. 통계가 있어도 2.5초다. |
| `supplement.threeRecords` | V2 | 1×6512 215초 | `allocationId` 비교마다 allocation 배열을 다시 펼친다. |
| `supplement.currencies` | V2 | 40×100 99초, 1000×4 63초 | unit이 많을 때 느리다. |

통계를 만들지 못하게 한 최악의 조건(autovacuum off)에서 `verify`는 1×1000이 V1 2.6초·V2 15.9초, 1×4000이 V1 10.2초·
V2 301초였다.

### planner 설정만 바꾸는 것은 해결이 아니다

수신 connection에 `enable_nestloop=off`를 걸면 작은 결과는 빨라지지만 큰 결과에서는 다른 검사가 느려진다. 1×6512 V2는
`supplement.currencies`가 412초, `supplement.threeRecords`가 427초가 돼 900초 lease 안에 끝나지 않았다. 137×100 V2
(51.7 MB)도 900초를 넘겼다. 같은 설정의 137×100 V1(42.2 MB)은 121초에 발행됐다(`stage` 45초, `verify` 60초,
`publishTx` 14초).

## 후보 검사 SQL

첫 측정의 harness(`6d13471`)에는 test 안의 대체 SQL 네 개(`sizedRewrites`)가 있었다. 저장 문서를 한 번만 펼치게 하고, `enable_nestloop=off`에서 나머지 검사와
함께 실행했다. **production에 넣지 않았고, 잘못된 결과를 거절하는지는 확인하지 않았다.** 정상 자료에서 거절하지 않는
것과 시간만 확인했다. 그때의 검사가 stage를 끝내기 전에 claim을 취소하고, 남은 stage(통계 없음)에 실행했다.

| unit × allocation | 지금의 V2 `verify` | 후보의 검사 13개 합계 | 후보에서 가장 느린 검사 |
|---|---|---|---|
| 1×4000 | 71초 | 0.5초 | `supplement.threeRecords` 0.23초 |
| 1000×4 | 194초 | 4.7초 | `evidence.matches` 4.1초 |
| 40×100 | 211초 | 0.4초 | `evidence.matches` 0.13초 |
| 1×6512 | 601초 | 1.1초 | `supplement.threeRecords` 0.26초 |
| 137×100 | 900초 초과 | 3.4초 | `evidence.matches` 1.4초 |

`지금의 V2 verify`는 앞 절의 값이며 Go 재계산을 포함해 후보 합계와 범위가 같지 않다.

- 합계의 대부분이 `evidence.matches`(현재 SQL)인 모양이 있다. lease에 비해 작지만 unit이 많을 때 느려진다.
- planner 설정 없이는 후보도 충분하지 않다. 통계가 없으면 `evidence.allocationRecord`(137×100에서 11초)와
  `supplement.threeRecords`가 nested loop를 고른다. 후보를 쓸 때는 검사 transaction의 planner 설정이나 staged 통계가
  함께 필요하다.
- `supplement.threeRecords`의 처음 후보는 근거 배열을 lateral로 펼친 뒤 join해 1×6,512에서 120초 안에 끝나지 않았다.
  배열을 먼저 펼친 materialized CTE로 바꾼 것이 위 값이다. 새 SQL은 최대 크기에서 계획을 확인해야 한다.
- 검사 밖에도 시간이 있다. `enable_nestloop=off`의 137×100 V1은 `verify` 59.7초 가운데 참조 검사가 약 4초였다. 나머지는
  Go 재계산과 staged page 조회(record 41,237행 한 번에 2.9초)이며 나눠 재지 않았다.

## 한도를 넘을 때 지금의 동작

아래는 2026-12-21의 실행이다. 지금 1×6513 V2는 발행되며 V2도 V1처럼 9,845건부터 거절된다.

| 상황 | 결과 |
|---|---|
| 1×6513 V1 | 발행 |
| 1×6513 V2 | 5번 다시 download하고 매번 staging 전에 거절. 5번째에 `TERMINAL_FAILURE`, Session `PROCESSING_FAILED`, `TEMPORARY_DEPENDENCY_FAILURE`, `retryable=false`, `userAction=WAIT_FOR_RECOVERY` |
| 1×9845 V1 | 같은 종료. 매번 29,500개 항목을 staging한 뒤 버린다(시도당 3초대). |
| 1×9845 V2 | 같은 종료(시도당 0.3~0.4초) |
| payload가 `maxAcceptedPayloadBytes` 초과 | download 전에 `RESULT_PAYLOAD_LIMIT_EXCEEDED`. [기존 test](NORMALIZATION_RESULT_VERIFICATION.md)의 범위다. Compute가 먼저 거절한다는 것은 code로만 확인했다. |

항목 한도 초과는 다시 받아도 같으므로 재시도가 결과를 바꾸지 않는다. 사용자에게는 일시 장애로 보인다.

## lease를 넘을 때

lease를 10초로 줄여 1×2000을 실행했다. V1은 3.5초에 발행됐다. V2는 세 번의 claim이 각각 10초에 취소됐고, 매번 dispatch
`RESULT_READY`, Session `VALIDATING`, 실패 code 없음, staging 8,020행 유지였다. download는 처음 한 번뿐이고 다시 선점하면
검증만 반복한다. `result_attempt_count`는 늘지만 재시도 한도는 실패를 기록할 때만 확인한다.

따라서 lease 안에 검증할 수 없는 결과는 끝나지 않고 반복된다. 선점 순서를 바꾸는 값도 기록되지 않으므로 뒤의 결과가
밀릴 수 있다. 반복의 무한함과 다른 결과의 지연은 code를 읽은 추론이며 실행하지 않았다.

여기까지는 측정 당시의 동작이다. [이후 수정](NORMALIZATION_RESULT_VERIFICATION.md#후속-lease-안에-끝나지-않는-결과)에서 두 동작을 test로 재현했고, 지금은 lease의 90%에서
작업을 취소해 `TEMPORARY_DEPENDENCY_FAILURE`의 재시도 예산에 기록한다. 따라서 다시 측정할 때 검증 시간의 한도는
lease 전체가 아니라 90%(기본 15분이면 13분 30초)다.

## 확인하지 않은 것

- 동시 수신, 여러 Worker, 삭제와의 동시 실행. heap·disk 사용량(`NWR-A17`).
- Linux, `-race`, 운영과 같은 DB 설정·장비, 실제 Compute HTTP.
- 9,844건 V2의 heap. 8 MiB 가까운 보충 행을 푸는 동안의 메모리는 재지 않았다.
- 새 SQL과 옛 SQL의 판정 동등성의 증명. [거절 확인](#거절-확인)은 고른 분기와 무작위 stage의 비교다.
- allocation이 1건인 unit이 많은 모양(측정 입력은 2건부터 만든다). issue가 많은 결과의 수신 경로 전체.
- 첫 계획 측정의 V1 실행 하나가 `TEMPORARY_DEPENDENCY_FAILURE`(staged 0행)로 한 번 끝났다. 다시 실행해 통과했고
  원인은 확인하지 못했다.
