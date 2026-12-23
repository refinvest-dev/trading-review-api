# 신규 Import pin identity의 Go 격리 구현 검증

기준일: 2026-11-21. Go 착수 main `bca041ae23d6a7f8f80db7794a172e286e022b85`(#104),
Context `61f29035bbb1547af0be4a6d98a1f99f600d4828`을 기준으로 구현했다. 착수 때 #102는 미병합이었다.
[이전 범위 결정](../docs/design/import-pin-support-candidate.md)의 1번을 [experiments/importpinidentity](../experiments/importpinidentity/README.md)에 구현했다.
실제 승인 provider/기존 receipt/legacy·DB/HTTP에 연결하지 않았다.

## 구현과 실제 소비자

정확 N/R-only shape·bounded strict parse·Unicode/중복 거절·UTF-16 정렬·최소 string escape·세 projection/hash 비교를 구현했다.
결과는 canonical string/hash 값이며 mutable Domain model·trusted flag·승인 principal/Facade가 아니다. 오류는 고정 진단과 zero result다.
첫 실제 소비자는 공식 oracle·경계·fuzz test다. 표준 library만 사용하며 Go dependency/go.mod/go.sum은 변경하지 않았다.
현재 runtime이 experiments를 import할 수 없다는 기존 architecture 규칙을 유지한다. 생산 코드 이식은 실제 provider 소비자/출처 계약과 별도로 검증한다.

## 공식 oracle 대조

[정본 snapshot과 원 SHA](../experiments/importpinidentity/testdata/README.md)를 고정했다. source Git blob 원 bytes와 snapshot을 exact 비교한다.
fixture의 입력·예상 projection/canonical text/hex/hash를 바꾸지 않고 Go 결과만 대조했다.
초기 snapshot은 checkout의 외부 CRLF 702개를 포함해 원 Git blob exact 검사에서 실패했다. 고정 commit의 LF blob(83630 bytes)으로 교체하고 모든 JSON 값/기대값이 동일함을 확인했다. oracle 파일의 byte SHA만 실제 blob에 맞췄으며 정답 hash를 재생성하지 않았다.

| 대상 | 실제 결과 |
|---|---|
| 6 pin / 18 triple | component 2개·composite의 projection·canonical JSON·UTF-8 hex·SHA-256 모두 일치 |
| 동등 표현 3개 | 재정렬/동등 Unicode escape/escaped slash의 세 결과 일치 |
| 관계 3개 | normalizer/terms 독립 변경과 composite 전파·NFC/NFD 구분 일치 |
| 거절 24개 | fixture의 고정 내부 실패 종류와 일치, 부분 결과 반환 없음 |
| 추가 경계 | 32 KiB 정확/초과·depth·128/129 terms·200/201 Unicode scalar·digest 201자·malformed/type/escaped 중복·surrogate 검사 통과 |
| canonical helper | HTML/slash·control 최소 escape·U+2028/U+2029/정상 U+FFFD·UTF-16/rune 순서 차이 통과 |

## 수행한 도구 검사

로컬 Go 1.27.3/Windows·CGO disabled에서 실행했다. cache/temp는 integration ignored 경로를 사용하고 DB 설정은 읽지 않았다.

```text
go test -json -count=1 -coverprofile=<local ignored coverage> ./experiments/importpinidentity
go test ./experiments/importpinidentity -run=^$ -fuzz=FuzzVerify -fuzztime=8s -parallel=2
go test -count=1 ./internal/architecture
go build ./cmd/...
go vet ./...
```

unit/fuzz seed를 포함한 test/subtest pass event 110개, fail/skip 0이었다. 해당 package의 statement coverage는 94.7%였다.
초기 fuzz는 32 seed·2 worker·fuzztime=8s 설정으로 306543 executions를 관측하고 성공했다.
Git blob snapshot 보정 뒤 unit/seed 110개·94.7%를 다시 확인하고 같은 fuzz 설정으로 재검증했다. 최종 실행은 cache를 포함한 baseline 43개·357303 executions/새 interesting 항목 9개로 성공했다(command elapsed 10.958s).
생성 corpus는 로컬 cache에만 남겼으며 production fixture/정답으로 승격하지 않았다.
format·architecture·build·vet이 통과했다. 로컬 전체 Go/PostgreSQL·race 검사를 새로 실행하지 않았다. PR의 정확 head CI 결과는 별도 확인한다.

## 정적 공급 검사와 digest 제한 보완

대조 중 Python 공급 검사기가 version의 200자 상한을 implementationDigest에도 적용하는 차이를 발견했다.
[Context Schema](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/fixtures/trading-import-pins/normalization-pin-hash-v1.schema.json)의 digest는 nonempty text이며,
기존 [Domain pins](../internal/modules/tradingrecord/internal/domain/versionset/versions.go)도 version scalar 상한과 digest exact text를 분리한다.
Python **정적 도구**의 digest cap만 바로잡고 전체 pin byte 한도·문자열 무결성·version/key 상한은 유지했다.
201자 digest 허용/201자 version 거절 회귀를 추가했다. Verify는 identity 단계이며 Domain 정책·실제 immutable digest/지원 승인까지 대체하지 않는다.

고정 공급 fixture 4개/5005 bytes 검사와 정적 회귀 method 10개가 통과했다. 기존 manifest/terms/evidence/release fixture와 Schema·public error/wire는 변경하지 않았다.
과거 [공급 계약 기록](IMPORT_PIN_SUPPLY_CONTRACT_REVIEW.md)의 9개 method/당시 SHA는 당시 실행 범위로 유지한다.

문서 검사: Markdown 278개·상대 링크 1964개, 변경 문서 링크 393개·anchor 9개·고정 source 14개를 확인했다. 변경 21개 파일과 사용자/환경 파일 20개 보존·공백 검사를 통과했다.

## 미실행과 다음 작업

Compute job·실제 승인 catalog/build/report·trusted release 공급, Origin/archive SQL/FK/UNKNOWN·행별 legacy proof·migration·authority/HTTP/운영 인계는 이번에 실행하지 않았다.
새 hash를 기존 Decode/Session/Compute V1/legacy에 소급 적용하지 않았다. known receipt에 현재 provider/과거 binary를 요구하는 변경도 없다.
다음 최소 단위는 [Origin/archive IPS-A 격리 SQL 검증](../docs/design/import-pin-physical-storage.md#실행해야-할-수용-항목)이다.
이 실험의 성공을 접수 업무나 실제 서비스 활성화 승인으로 확대하지 않는다.
