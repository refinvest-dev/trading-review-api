# 분석 결과 V2 검증 격리 구현 기록

Context [ADR-107](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md)이 채택한
세 가지 가운데 **결과 V2의 검증**만 구현했다(2026-12-26). [U10의 수신·검증](ANALYSIS_RESULT_RECEIPT_VERIFICATION.md)을 V1에서 V2로 바꾼 것이며
hash와 규칙의 정본은 [결과 무결성 문서의 V2 절](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md#result-v2-adr-107)이다.

**하지 않은 것:** pair 목록 조회(`listOwnerExposureChangePairs`)와 그 저장, 접수의 거래 수 한도. 새 migration은 없다. 분석 접수와 조회는 계속 꺼져 있다.
(후속: [pair 저장과 목록 조회](ANALYSIS_PAIR_READ_VERIFICATION.md)와 [접수의 거래 수 한도](ANALYSIS_TRADE_LIMIT_VERIFICATION.md)를 구현했다.)
(후속 2026-12-28: membership의 근거 목록은 존재만 확인하던 것을 [그 거래의 근거 전체와 같은지](ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md#발행-전-검사)로 바꿨다.)

**이 기록을 쓸 때의 Compute와는 함께 동작하지 않았다.** job create가 V2 쌍을 보내는데 Compute `1b36314`의 create schema는 V1만 받는다. 그 schema로 직접 확인했고
두 version 필드에서 거절됐다. Compute가 V2를 만들기 전에는 [실제 Compute test](ANALYSIS_PIPELINE_VERIFICATION.md)(opt-in)도 통과할 수 없다.
(후속 2026-12-26: Compute `main` `61d7dd5`가 V2만 만들고 받는다. [compute-api#142](https://github.com/refinvest-dev/compute-api/pull/142)·[#143](https://github.com/refinvest-dev/compute-api/pull/143). 실제 Compute test가 통과했다.)

## 구현

| 위치 | 내용 |
|---|---|
| [지원하는 쌍](../internal/modules/analysis/internal/domain/protocol.go) | `…RESULT_SCHEMA_V2`·`…RESULT_HASH_V2` 하나. create 요청, descriptor, payload, section digest, manifest가 함께 쓴다 |
| [이전 거래 묶음과 pair](../internal/modules/analysis/publication/internal/domain/exposure.go) | 아래 규칙과 공개 `values` |
| [후보 role](../internal/modules/analysis/publication/internal/domain/item.go) | `AFTER_WINDOW` 제거 |
| [Revision 참조](../internal/modules/analysis/publication/internal/application/references.go) | ReviewUnit의 종목·방향을 고정 Revision의 manifest에서 함께 읽는다. 없으면 Revision 손상으로 보고 Run을 보류한다 |

## 규칙

| 어긋남 | code |
|---|---|
| V1 쌍, 섞인 쌍, V1 section digest 이름, V2 안의 V1 필드·role | `RESULT_SCHEMA_UNSUPPORTED` |
| 묶음의 필드·방향, `baselineGroupId`와 그 구성 값의 불일치, 빈 묶음, 묶음 안의 중복 ID, 개수 0과 `null` 묶음의 불일치 | `RESULT_SCHEMA_UNSUPPORTED` |
| 묶음의 정렬 위반이나 중복 | `RESULT_PAYLOAD_PARSE_FAILED` |
| `pairCount`와 실제 pair 수 | `RESULT_COUNT_MISMATCH` |
| 없는 묶음, 다른 통화, 진입 거래와 다른 종목·방향, 가장 긴 개수와 묶음 길이의 불일치, 없는 ReviewUnit, 묶음의 합집합과 `PRIOR_BASELINE` membership의 불일치 | `EVIDENCE_REFERENCE_INVALID` |

- 지원하지 않는 version 쌍은 전에 `RESULT_VERSION_PIN_MISMATCH`였다. ADR-107에 맞춰 바꿨다. VersionSet이나 Metric definition version이 다르면
  그대로 `RESULT_VERSION_PIN_MISMATCH`다.
- 정렬 위반과 중복 묶음은 계약이 code를 따로 정하지 않아 다른 정렬 위반과 같은 code를 쓴다.
- `pairCount` 비교는 계약의 V2 추가 규칙에 없다. 6단계의 "배열과 구조상 개수의 일치"로 보고 더했다. pair 조회의 `total`이 `pairCount`와 같아야 하므로,
  다르면 발행한 뒤에는 고칠 수 없다.
- 묶음 안의 시간 순서와 후보가 30분 안인지는 확인하지 않는다. 앞의 것은 계약이 생산자의 책임으로 정했고, 뒤의 것은 7단계의 확인 목록에 없다.

**공개 값.** Metric 색인 JSON의 `values`에서 `pairs`와 `baselineGroups`를 뺀다. 그래서 Review·Metric 조회의 응답도 채택된 공개 schema의 모양이 됐다.
두 목록은 원본 payload chunk에 그대로 있다. pair 조회를 만들 때 발행 단계의 pair 저장을 더해야 하며, 그 전에 발행한 결과에는 pair row가 없다.

## 확인

- [고정 vector](../internal/modules/analysis/publication/internal/domain/testdata/result-integrity-v2.json)는 Context와 byte가 같다. production code가 여섯 section hash,
  세 `metricHash`, `evidenceHash`, `resultHash` `8ef0b0b6…`를 다시 계산해 일치했다(`TR-ACC-ANALYSIS-049`의 Go 몫).
- V1 vector는 거절을 확인하는 test에만 쓴다. 그대로 준 것과 이름만 V2로 바꾼 것을 모두 거절한다(`TR-ACC-ANALYSIS-050`).
- vector에는 거래의 종목·방향이 없어 단위 test는 값을 정해 준다. [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_publication_test.go)의
  합성 결과에 pair 하나와 묶음 하나를 넣어 실제 Revision manifest의 값으로 통과하는 것을 확인했다.
- 새 규칙에 결함 23가지를 하나씩 넣어 모두 test가 잡는지 확인했다. 처음에 세 가지를 놓쳤다. 하나는 다른 검사와 겹치는 조건이라 지웠고 둘은 test를 더했다.
- 채택된 공개 OpenAPI로 Review·Metric·ReviewUnit 응답의 schema를 확인했다(opt-in).
- 공개하지 않게 된 pair 목록을 재던 `TestAnalysisPairReadMeasurement`는 지웠다. pair page의 크기는 pair 조회와 함께 잰다.

## 실행

2026-12-26, Windows 11, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55484`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지 않았고
Compute·Context checkout은 읽기만 했다. [U12](ANALYSIS_PIPELINE_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 썼다. 코드는 `main` `9e2c166` 위다.

| 검사 | 결과 |
|---|---|
| gofmt, `go vet ./...`(바꾼 package는 Linux 대상도), `go build`, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 589개(묶음 8개를 동시에) | 통과 576, 실패 0, 건너뜀 13 |
| 나머지 package 70개 | 통과 |

- 건너뛴 13개는 크기 측정, 실제 Compute 실행, 다른 test가 부르는 보조 process다.
- 그 전에 한 번 `analysis/deletion`의 Compute client test 하나가 실패했다. 다시 실행한 것과 전체 실행에서는 통과했다. 이 변경이 건드리지 않는
  package이며 원인은 확인하지 않았다.
- 미실행: `go test -race`, Linux(CI), V2를 만드는 실제 Compute와의 연결.

## 남은 것

- (완료) Compute의 V2 생산과 실제 Compute 결과의 수신. `analysis` Worker 모드는 V2를 만드는 Compute를 배포한 뒤에만 켠다. (정정 2026-12-27: `61d7dd5`는 V2를 만들지만 재진입 거래를 빠뜨린다. [compute-api#144](https://github.com/refinvest-dev/compute-api/pull/144)를 넣은 `eb34100` 이후여야 한다.)
- 접수의 거래 수 한도는 [후속](ANALYSIS_TRADE_LIMIT_VERIFICATION.md)에서 구현했고, 큰 V2 결과의 검증도 거기서 쟀다. V1의 [측정](ANALYSIS_PIPELINE_VERIFICATION.md#arp-a12-큰-결과)은 V2의 근거가 아니다.
