# Import pin 준비 값·Native binding 격리 검증

기준일: 2026-11-22. Go main `3820e76d378b7540e3d327b00d989d04ff0b8beb`(#108 병합), Context `61f29035bbb1547af0be4a6d98a1f99f600d4828` 기준이다.
[확정 소비자 계약](../docs/design/import-pin-consumer-contract.md)의 1번을 [31번 구현 지도](../docs/architecture/31-import-pin-values.md)에 따라 수행했다.
실제 Create/Store/provider/receipt·module 조립과 DB/공개 wire는 변경하지 않았다.

## 변경 범위와 근거

기존 importpins Port에 값 파일 3개/테스트 1개, Adapter에 binding 파일 2개/테스트 3개,
해당 Adapter가 소비하는 pinidentity leaf에 원본에서 이관한 구현 3개/테스트 4개를 추가했다. 총 Go 파일 16개다.
기존 Go source/Selection/ResolvePins/codec·Domain Session·contract/importcreate는 그대로다.
새 비즈니스 Aggregate/공통 부모·Port interface·외부 SDK·go.mod·migration·HTTP route는 추가하지 않았다.

identity 구현/시험은 [선행 검증본](https://github.com/refinvest-dev/trading-review-api/blob/3820e76d378b7540e3d327b00d989d04ff0b8beb/experiments/importpinidentity/README.md)의 parser/canonical/검증을 실제 모듈 소비 위치로 이관했다.
runtime은 experiments를 import하지 않는다. 원 실험은 당시 증적/회귀로 보존했고, 새 source는 자기 package에서 검증한다.
새 identity test가 기존 고정 Context artifact를 test-only 상대 경로로 읽는다. 원 파일 SHA `26cc664a6aad8def936d45df4caae9dc0431bbd4bde582927b4e91fb59069fac`·6 pin/18 triple·3 equivalent·3 relation·24 rejection의 기대값은 변경/재생성하지 않았다.
원 artifact가 experiments 아래 있다는 사실을 runtime 파일 의존/실험 package import로 확대하지 않는다.

## 실제 로컬 실행

Go 1.27.3/Windows·CGO disabled, 기존 integration 소유 cache/temp와 필수 DB 환경 guard를 사용했다.
이번 로컬 target은 순수 검증이므로 DB 연결/SQL·서비스/E2E는 실행하지 않았다. URL/credential·환경 파일을 출력/변경하지 않았다.

```text
go test -json -count=1 -timeout=2m ./internal/modules/tradingrecord/internal/adapter/outbound/importpins/... ./internal/modules/tradingrecord/internal/port/outbound/importpins
go test -count=1 ./internal/architecture
go build ./cmd/...
go vet ./...
go test -run=^$ -fuzz=FuzzVerify -fuzztime=10s -parallel=2 ./internal/modules/tradingrecord/internal/adapter/outbound/importpins/pinidentity
go test -run=^$ -fuzz=FuzzBindNative -fuzztime=10s -parallel=2 ./internal/modules/tradingrecord/internal/adapter/outbound/importpins
```

위 경로는 실행 당시 기준이다. 현재 package는 `tradingrecord/importing/internal/{adapter,port}/importpins`에 있다.

최종 **175 test/subtest pass, fail/skip 0**: Port 16, identity 110, Adapter(기존 codec 회귀/새 binding/fuzz seed 포함) 49.
format·architecture·build·전체 vet도 통과했다. 첫 162 pass 뒤 초기 Native 생성 제약/속성 seed·자원 오류 분류를 보완했고 최종 재실행도 실패/skip 없이 통과했다.
identity fuzz는 10초/2 worker 요청에서 6535회, 마지막 binding fuzz는 22159회 실행을 관측했고 실패가 없었다. 실제 elapsed는 worker 종료/정리를 포함한다.
이는 해당 환경/seed/window의 관측이며 전체 입력·운영 안전성/성능 보장이 아니다. 로컬 race/전체 Go suite는 새로 실행하지 않았고 정확 PR head CI는 별도로 확인한다.

## 관측한 성질

| 항목 | 실제 결과 |
|---|---|
| 값/복사 | 입력 및 getter의 terms/Analytics pointer/map 변경이 보유 값에 전파되지 않음. nil Analytics 보존 |
| 원문/자원 | CRLF 포함 raw bytes·크기·사본의 SHA 보존. manifest256KiB/evidence64KiB/terms256KiB 정확/초과와 빈 입력 거절 |
| 출처 | V1 rule·ASCII ID/100 상한·lowercase SHA·zero/미지원 rule·원 artifact 참조 검사 |
| Native 준비 | Analytics/empty terms 부적합, 원문과 typed pin 불일치, selected profile/policy/terms 참조 불일치에서 zero prepared 반환 |
| hash | 원 Native 규칙의 세 hash·UTF-16 key 순서·Unicode/동등/거절 oracle/경계 110 pass. 타입 정의 자체를 승인으로 삼지 않음 |
| metadata | duplicate key/profile/instrument·case alias·unknown/잘못된 role·BOM/UTF-8/surrogate/trailing JSON·schema 숫자 형식·dangling binding 거절 |
| 예산 분류 | pin map 개수/metadata depth·byte 초과를 resource 오류로 구분. budget을 identity/binding 의미 실패로 일괄 변환하지 않음 |
| 공유 snapshot | 동시 독자 8개가 반환 map·Origin/archive 사본을 변경해도 원 값 유지. race는 CI에서 별도 검증 |
| 승인 한계 negative control | 같은 terms version ID에 priceTick을 바꾸고 원 SHA 참조를 일관되게 갱신하면 binding-only 검사는 통과. 실제 full Schema/trusted release/build/report/Compute descriptor 승인이 필요한 이유를 관측 |

전체 V1 Schema나 미선택 profile 의미·evidence/build/report의 신뢰·전체 공급 snapshot/실제 지원은 이 selected-binding factory가 검증하지 않는다.
신뢰된 provider의 외부 승인 검증을 생략하고 이 반환 값을 접수에 연결하면 안 된다. 이번에는 그 연결 자체를 하지 않았다.

## 문서와 source 보존 검사

Markdown 286개·상대 링크 2,057개를 검사했다. 변경 문서 13개의 상대 링크 469개·anchor 9개와 고정 source path 18개·source anchor 2개가 유효하다.
fence/공백·허용 변경 29개(Go 16/문서 13)·신규 Go format을 확인했다. identity 구현 3개는 package/doc comment 변경을 제외한 선행 검증본과 정확히 같고,
고정 oracle 원 bytes 83,630개/SHA도 일치했다. 환경/사용자 파일 20개 hash와 다른 저장소의 기존 상태/추적 파일을 보존했다.

## IPC-A별 범위

| ID | 이번 상태 | 남은 범위 |
|---|---|---|
| A01 | 공통/준비 값의 복사·원문·공유 보유 검증 | 실제 receipt/Store/조립 입출력 연결 |
| A02 | selected metadata binding·identity·적용 예산 일부 검증 | 전체 Schema·release/trust·모든 profile/actual terms/Compute 수용 |
| A03 | 실제 architecture 검사·새 runtime의 experiment import 없음 확인 | 후속 Create/Store 조립 변경 뒤 재검증 |
| A04~A06 | 실제 Create/Store/Complete 변경·SQL 미실행 | Session/Origin/archive/원 mapping 원자성·지연 commit·원 inserted binding |
| A07~A11 | 실제 준비 실패/replay-only/miss·오류 번역 미구현 | 소비자 Tx/fence/현재 Guard·원 receipt·취소/UNKNOWN/cleanup 수용 |
| A12 | common Analytics 보존/Native 거절·명시 rule/zero 구분 일부 검증 | 실제 legacy proof/producer별 decoder·원 stored receipt 지원 |
| A13 | 실제 Create Guard/raw-only/full 삭제 연결 미실행 | 현재 authority/owner·삭제 control/전체 writer·실제 경합 |
| A14 | 공개 contract/원 fingerprint/namespace·기존 source 보존 확인 | 후속 consumer/HTTP·wire/운영 회귀 수용 |

로컬 기존 DB/ID history·legacy inventory·backup restore·Compute full terms·운영 단일 writer 인계도 실행하지 않았다.
다음은 소비자 계약 2번, 기존 Create/Store/receipt/Complete·조립/오류 경계의 Native 격리 연결 범위를 먼저 명시하는 것이다.
