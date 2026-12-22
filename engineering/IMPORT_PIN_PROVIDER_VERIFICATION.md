# Import pin provider 격리 구현·검증

작성일: 2026-11-22. 기준 main `6765b44e782209bd8f099b54f9dd45e1c26bfcb6`.
[33번 구현](../docs/architecture/33-import-pin-provider.md)과 [공급 V1](../docs/design/import-pin-supply-contract.md)의 전체 검증을 연결했다.
실제 승인 release/운영 공급은 없으며 source 지원 후보·synthetic fixture를 승인 근거로 승격하지 않았다.

## 변경 범위

기존 importpins Adapter 안에 bounded loader/strict Schema·전체 profile/terms/build/report 검증과 immutable policy 선택을 구현했다.
공개 조립 NewPinResolver(당시 root NewImportPinResolver) → Adapter의 명시적 준비 진입점과 작은 공개 신뢰 tuple을 추가했다.
JSON Schema 데이터는 기존 네 정본으로부터 생성하며 새 검증 의존성 jsonschema/v6 v6.0.3을 고정했다.
기존 Create/Prepare·원 receipt·Tx Runner/Store/SQL·hash/vector·원 synthetic artifact·환경 파일은 변경하지 않았다.

## 실제 검증

Windows PowerShell·Go 1.27.3·CGO_ENABLED=0. PostgreSQL 테스트는 loopback refinvest_integration의 test-only schema를 사용했다.
아래 pass는 Go의 test/subtest event 수이며 package 수·별도 수용 시나리오 수가 아니다. 실행 범위끼리 중복된다.

| 검사 | 실제 결과 |
|---|---|
| TradingRecord 전체 `go test -json -count=1 -timeout=3m ./internal/modules/tradingrecord/...` | 802 pass, 실패/skip 0. provider 단위와 실제 Import Create/Store PostgreSQL 포함 |
| 전체 `go test -json -count=1 -timeout=3m ./...` | 1312 pass, 실패/skip 0 |
| Architecture test | 31 pass, 실패/skip 0. 기존 허용 import 경계 유지 |
| `go build ./cmd/...`, `go vet ./...` | 성공 |
| `FuzzSupplyReleaseRejectsWithoutPanic`, 10초·2 worker | 31,128회 실행, panic/실패 없음. 모든 입력 공간 검증을 뜻하지 않음 |
| Schema generator `--check` | 정본 네 Schema와 생성 runtime 데이터 일치 |
| 기존 Python 공급 verifier·거절 회귀 | 고정 synthetic 파일 검사와 10개 회귀 성공 |

Go의 보관된 원 bytes/default·exact 선택·16 profile/128 instrument 정상 경계와 초과·34 artifact/2 MiB·byte/depth 경계를 검사했다.
미선택 profile·공유 terms·중복 ID/SHA/참조·strict JSON·lone surrogate·정수 literal/거대 exponent·decimal·hash 변조를 거절한다.
같은 version의 실제 priceTick과 모든 관련 SHA를 일관되게 바꿔도 원 독립 support tuple과 다르면 거절하는 사례를 포함한다.
동시 Resolve·caller mutation 격리·원 bytes 보존·준비 후 opener/verifier 미호출·준비 Context 종료 뒤 사용을 검사했다.
실패/읽기/Close 오류·취소 시 nil provider/resolver·기존 안전한 오류와 열린 stream 정리를 확인했다.
협조적인 테스트 reader/verifier의 취소 검사이며 임의 blocking 외부 구현을 강제 중단하는 시험은 아니다.

[실제 in-process 연결 검사](../internal/modules/tradingrecord/tests/integration/importcreate/provider_test.go)는 fixed synthetic 공급을
root에서 준비한 뒤 기존 Create에 주입해 Session/Origin/archive/mapping의 동일 Tx 저장을 확인했다.
현재 provider를 실패시키더라도 known key의 원 receipt가 유지되며 공급 오류에는 신규 행이 생기지 않는 것을 검사했다.
실제 사용자 authority·HTTP/Compute를 연결한 결과는 아니다.

전체 Go 207개 파일의 format 정합성과 `go mod tidy -diff`를 통과했다.
전체 Markdown 292개·상대 링크 2,175개, 변경 문서 링크 497개·anchor 16개·고정 source 경로 13개와 공백/허용 변경 범위를 검사했다.
기존 사용자·환경 파일 20개의 hash와 다른 저장소 상태를 보존했다. PR head CI는 해당 PR의 실제 check 결과를 따른다.
로컬 helper와 raw 로그는 integration의 ignored 작업 공간에만 보관한다.
이전 [Tx 가독성 작업](APPLICATION_TX_FLOW_VERIFICATION.md)의 Windows 실패/격리 성공 기록은 당시 결과로 보존한다.
이번 전체 실행은 성공했지만 그 사실만으로 이전 간헐 실패의 원인을 규명했다고 해석하지 않는다.

## 미실행·잔여 조건

- 실제 전체 catalog/Compute-supported profile·실행물 측정·독립 report 생성/검토·보호된 승인/철회 설치.
- filesystem/read-only 배포 installer·env/startup/readiness·hot reload·HTTP/Worker activation.
- 전체 heap peak/동시 요청 메모리·지연/부하. bounded bytes와 shared SHA 시험을 메모리 성능 수치로 표시하지 않음.
- 실제 대상 DB migration/history·legacy decoder/proof·전체 writer/삭제/restore·운영 단일 writer 인계.
- 실제 서비스 HTTP/Compute E2E. integration 계약 sync/E2E는 이번 범위에서 실행하지 않음.

제품 정책/Schema를 재확정하거나 receipt에 현재 provider/과거 binary를 다시 요구하는 작업이 아니다.
다음 단위는 실제 release 공급 근거와 보호된 조립/installer의 수용 범위를 좁혀 정한다.
