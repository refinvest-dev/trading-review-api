# Import pin provider/legacy 규칙 재검토

검토일: 2026-11-19. Go main `8cd5642731a9362e2d56b8d5c9eb323be45434a4`, Context 검토 전 `988ba63b9f0eecb8d9cdf83845964ea8d5d30029`·보완 source `42f1b51f8fb75e84063f8c5ef110052f6655861a`,
Core `a25422c12a781d854713defc2f9cf4169aed70e2`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`를 기준으로 한다. 선행 Go #95는 merge `8cd5642731a9362e2d56b8d5c9eb323be45434a4`를 API로 확인했다.
사용자의 권고안 재검토/반영 요청을 근거로 [ADR-0003](../docs/adr/0003-manifest-backed-import-pins.md)의 기술 방향을 채택했다.
제품 의미는 [Context ADR-084 보완](https://github.com/refinvest-dev/context/blob/42f1b51f8fb75e84063f8c5ef110052f6655861a/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)을 먼저 작성했으며 PR merge/CI가 정책 채택 근거는 아니다.

## 검토 결과와 보완

- 초기 불변 배포 manifest·경로/선택 설정·작은 provider를 채택했다. 새 registry 서비스/table·hot reload·Create마다 live Compute 조회를 추가하지 않는다.
- 구조/identity/지원 조합의 근거를 구분한다. 실제 승인 schema·정본 projection/vector·배포 digest 근거가 없으면 새 provider를 활성화하지 않는다.
- manifest는 현재 생존/긴급 차단의 전파 장치가 아니다. 후속 실행 admission과 기존 명시 cutover gate를 별도로 적용한다.
- legacy 형식 미지원과 검증된 손상을 구분한다. 입증된 과거 형식의 명시 decoder만 허용하고 raw JSON/원 identity/mapping을 재작성하지 않는다.
- 파일 schema/예산·선택 규칙/오류 예제·Compute 대응·legacy inventory는 실제 provider 코드 전에 고정할 gate다. 함수/파일 배치 같은 내부 상세와 구분했다.

## source에서 확인한 차이

| source | 실제 확인 | 판단 |
|---|---|---|
| [Core 설정](https://github.com/refinvest-dev/core-api/blob/a25422c12a781d854713defc2f9cf4169aed70e2/app/src/main/kotlin/com/refinvest/core/config/TradingVersionConfiguration.kt) | configured JSON 필수 필드/hash 형태 검사 후 다시 직렬화 | exact canonical hash·배포 지원 승인 증거가 아님 |
| [Core Create](https://github.com/refinvest-dev/core-api/blob/a25422c12a781d854713defc2f9cf4169aed70e2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt) | 고정 V1 정책과 신규 currentJson | 기존 사실이며 Go의 신규 승인 provider 구현이 아님 |
| [Compute registry](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/versions.py) | normalization/reconstruction 합성 실행 값·자체 hash·exact equality | nested Session pin과 직접 같은 JSON이 아님. 정본 projection/vector 대응 필요 |
| [Go callback/codec](../docs/architecture/30-import-creation-admission.md) | 주입 경로·구조 검증 구현 | 실제 registry/default provider/legacy decoder 없음 |

source/config에서 정상처럼 보인다는 이유로 production pin을 승인하거나 실제 DB가 같은 형식이라고 추정하지 않았다.
특정 정본 hash projection의 모호성은 실제 구현 전에 해결하며 새 codec/hash field를 편의상 정의하지 않는다.

## 실제 검사

Context 변경 Markdown 2개의 상대 링크 73개·anchor 3개·고정 source 3개와 공백/변경 범위 검사가 통과했다.
기존 Markdown 회귀 3개·Analytics 정적 계약(로컬 Markdown 링크 477개)·Import draft 정적 검사(116 examples/39 schema cases/20 rejected mutations)가 통과했다.
Go 변경 Markdown 11개의 상대 링크 326개·anchor 8개·고정 source 19개와 공백/변경 범위 검사가 통과했다. 환경/사용자 파일 20개 hash를 보존했다.
Context commit 기준 read-only impact plan은 Core 문서 2개의 update를 제시했다. 직접 snapshot apply하지 않았다.
Web OpenAPI snapshot update 1개도 제시됐으나 변경 전 Context SHA의 plan에서도 동일하게 관측된 기존 차이다. 이번에 OpenAPI/Web 파일을 변경하지 않았으며 sync 일치 성공으로 보고하지 않는다.
로컬에서는 새 provider 구현 테스트·DB/Compute/HTTP/E2E를 실행하지 않았다. 기존 suite의 PR CI와 새 provider 수용은 구분하며 선행 #95 CI를 새 provider 수용 성공으로 해석하지 않는다.

## 미실행과 다음 순서

[IPR-A01~08 계획](../docs/design/import-pin-provider.md#수용-계획)은 아직 미실행이다.
실제 manifest/loader·등록/배포 승인·canonical vector/언어 간 대응·legacy 저장 inventory/decoder·실제 DB/HTTP/운영 수용은 없다.
다음은 pin 종류별 projection/Compute 대응표·legacy 형식/원 binding의 읽기 전용 조사 및 schema/고정 vector 작성이다.
실제 환경 값/데이터를 문서/로그에 복제하지 않으며 DB 수정·자동 backfill·runtime 설정 활성화를 하지 않는다.
