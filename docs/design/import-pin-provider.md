# Import pin provider와 legacy 호환성 설계

상태: 공급 방식/읽기 경계는 [Go ADR-0003](../adr/0003-manifest-backed-import-pins.md)으로 채택했다.
제품 의미는 [Context ADR-084 보완](https://github.com/refinvest-dev/context/blob/42f1b51f8fb75e84063f8c5ef110052f6655861a/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)이 우선한다.
[Create 접수 구현](../architecture/30-import-creation-admission.md)은 존재하며 실제 승인 provider/manifest·legacy decoder 확장은 아직 없다.
[검토 기록](../../engineering/IMPORT_PIN_PROVIDER_REVIEW.md)의 고정 source와 미실행 범위를 함께 읽는다.

제품 후속의 다섯 항목은 [ADR-085 적용](import-pin-policy-adoption.md)으로 확정했다. 신규 hash·초기 profile·terms·출처/실패의 의미는 재논의하지 않고 고정 vector/저장 상세와 실제 수용을 이어간다.

## 정한 범위

신규는 검증한 불변 배포 manifest에서 정책/exact VersionSet과 지원 근거를 하나로 선택한다.
`.env`는 경로/선택 설정을 공급하고 Domain/Application은 파일/env를 읽지 않는다. 초기에는 원격 registry·동적 registry table·hot reload가 없다. 신규 원 승인 출처의 저장 carrier는 ADR-085 최소 의미에 맞춰 별도 설계한다.
Core는 초기 중계, Go는 TR pin 선택·상태, Compute는 실제 exact 실행 지원을 소유한다.
manifest envelope를 existing wire/hash/저장 VersionSet JSON에 삽입하지 않는다. 원 접수 출처 연결은 별도의 저장 계약으로 보존한다.

| 경로 | 사용하는 근거 | 호출/검증 |
|---|---|---|
| provider 조립 | 불변 manifest·정본 vector·배포 구현 지원 근거 | 완결된 snapshot 검증, 불명확/모호하면 조립 실패 |
| 새 key | 신규 선택이 승인된 정책/profile | 생략 policy의 default 또는 명시 policy의 결정된 조합 선택 |
| known key | 원 mapping/Session pin·현재 owner/parent/삭제 Guard | 신규 provider/current 지원 여부를 요구하지 않고 bounded receipt 복구 |
| 실제 실행 | 원 pin과 해당 실행의 registry/support gate | Validate/Compute exact 확인. 이 문서로 Validate/Retry profile을 채택하지 않음 |

default 선택·명시 policy의 허용 조합·선택 대상이 없거나 여러 개인 경우를 파일 계약에 명시한다.
profile이 여러 개라는 이유로 버전 문자열 정렬/최신 label·가까운 버전으로 자동 선택하지 않는다.
선택 후 current만 바뀐 경우 prepared pin은 보존한다. 명시 차단/cutover는 별도 gate를 따른다.
정적 manifest는 Compute 현재 생존이나 긴급 철회 전파·미래 작업 성공을 보장하지 않는다.

## 승인 검증의 세 단계

| 단계 | 검증할 내용 | 대체 근거로 사용할 수 없는 것 |
|---|---|---|
| 구조 | 정확한 metadata schema·UTF-8/중복/알 수 없는 필드·필수 policy/VersionSet·기존 저장 제약 | 비공백 JSON·DTO 생성 성공 |
| identity | 종류별 정본 projection/canonical codec·각 component/composite hash·고정 vector | 단순 SHA-256 64자리·파일 checksum·일반 Marshal 결과 |
| 지원 | 정책/Normalizer/Reconstruction/해당 Analytics의 조합·역할별 producer/reader·불변 implementation digest 연결 | 같은 V1 이름·SemVer 추정·source commit 또는 mutable image tag |

기존 [codec](../../internal/modules/tradingrecord/importing/internal/adapter/importpins/codec.go)은 구조를 검증하고 원 JSON을 보존한다.
파일 hash는 원본 공급물 확인용이며 내부 VersionSet hash와 다르다. 선언된 digest의 형식/문자열 확인과 실제 배포물의 digest 일치도 구분한다.
terms map·선택 Analytics·stage/profile별 applicable 필드는 정본에 맞춰 다루며 값이 없다는 이유로 임의 구성/빈값을 채우지 않는다.
Create 이전/이후에 고정되는 값의 정확 경계를 먼저 확인한다. 현재 명시 empty terms map 허용을 근거 없는 실제 instrument 지원 승인으로 해석하지 않는다.

## 현재 source의 대응과 차이

| source | 확인한 사실 | 다음 구현에서 지킬 경계 |
|---|---|---|
| [Core 설정](https://github.com/refinvest-dev/core-api/blob/a25422c12a781d854713defc2f9cf4169aed70e2/app/src/main/kotlin/com/refinvest/core/config/TradingVersionConfiguration.kt) | 설정 JSON 필수 필드·hash 형태 등을 검사하고 다시 직렬화해 반환 | 실제 hash/배포 지원 승인 증거로 복사하지 않음 |
| [Core Create](https://github.com/refinvest-dev/core-api/blob/a25422c12a781d854713defc2f9cf4169aed70e2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt) | 고정 정책 V1·신규 분기의 currentJson 저장 | Go ADR-084 원 policy replay와 구분. 기존 저장 원문은 DB의 실제 값을 조사 |
| [Compute versions](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/versions.py) | normalization/reconstruction이 합쳐진 실행 VersionSet과 정확 지원 비교 | Session의 nested pin과 JSON을 그대로 복사/alias하지 않음 |
| [Go 조립](../../internal/modules/tradingrecord/importing/create.go) | 필수 ResolvePins·구조 codec·안전한 오류 경계 | 실제 승인 provider·release 지원 근거는 후속 |

Core nested pin → Compute 실행 projection의 필드·digest·hash 대응을 고정해야 한다.
기존 계산/result/input hash codec은 서로 다르므로 하나의 새 JSON hash로 통합하지 않는다.
현재 source 간 표현 차이만으로 과거 pin이 손상됐다고 단정하지 않는다. 대응이 불명확하면 provider 활성화를 멈추고 정본/고정 vector를 먼저 보완한다.

## legacy 읽기와 실패 분류

실제 저장 값의 형식·producer/시점·policy/pin·원 mapping과 parent 관계를 읽기 전용 inventory로 확인한다.
운영/개발 DB를 자동 초기화하거나 설정의 currentJson을 과거 저장 원문으로 간주하지 않는다.

| 분류 | 동작 |
|---|---|
| 정상/지원하는 형식 | 현재 Guard 뒤 원 receipt 복구 |
| 신규 profile 비허용 또는 실행 종료 | 원 값이 정상이라면 원 receipt 복구. 실행/repin은 없음 |
| 저장 형식 미지원 | 손상 단정 없이 안전하게 중단. 정확 producer/schema와 oracle 조사 |
| 입증된 과거 정상 형식 | 필요한 형식만 명시 decoder·동일 identity vector로 지원 |
| 해당 codec에서 검증된 손상·누락·binding 불일치 | 안전한 저장 정합성 오류, 자동 보정 없음 |

decoder 선택은 입증된 형식/producer 근거로 명확해야 한다. 여러 형식을 추측해 성공하는 decoder에 맡기지 않는다.
호환성 layer는 내부 해석 경계다. 원 JSON/ID/hash/fingerprint/mapping을 재작성하지 않고 의미 있는 unknown field를 버리지 않는다.
producer별 규칙이 불명확하면 hash 재계산의 전제도 충족하지 않는다. 무조건 재직렬화한 hash와 비교해 손상으로 표시하지 않는다.
legacy decoder는 신규 선택 승인 provider/현재 availability를 의존하지 않는다. 정상적인 retired pin의 receipt 복구에 과거 binary 재배포를 요구하지 않는다.

현재 Go codec은 모르는 형식을 안전한 Integrity 오류로 중단한다. 지원 형식 조사·내부 진단 분류/호환 decoder 추가는 미구현이며
이 문서로 오류 처리가 달라졌다고 주장하지 않는다. 기존 public 오류 catalog를 유지하고 raw metadata/driver/provider 원문을 노출하지 않는다.

[manifest 파일 계약/예산/선택](import-pin-manifest.md)과 [Compute bridge/hash·source inventory](import-pin-compute-mapping.md)를 후속 구체화했다. Schema/합성 예시는 구조 검증용이며 실제 component hash/승인·legacy DB inventory는 아직 없다.

[ADR-085 신규 vector](https://github.com/refinvest-dev/context/blob/8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc/fixtures/trading-import-pins/README.md)와 [원 출처/terms 논리 계약](import-pin-provenance-storage.md)을 후속 작성했다. 현재 source의 실제 구현/미구현은 검토 기록을 따른다.

## 소비자 계약 후속

[Go 내부 소비자 계약](import-pin-consumer-contract.md)에서 준비/원 receipt 분리·단일 snapshot·command Store 원자 저장·준비 실패 replay-only/오류 우선순위를 확정했다. [값/순수 Native binding](../architecture/31-import-pin-values.md)은 격리 구현했고 실제 provider/Store·기존 Create/receipt는 유지했다.

## 구현 전 고정할 항목

아래는 공급/수용 체크리스트다. hash projection·초기 profile·terms 사전 고정·최소 출처·실패 정책은 ADR-085로 확정됐다. 신규 vector는 작성/독립 검증했고 [물리 carrier](import-pin-physical-storage.md)·[공급 artifact](import-pin-artifact-supply.md)는 기술 우선안이다. 실제 SQL/승인 evidence·legacy 실측과 runtime 수용은 아직 필요하다.

1. 공급 파일 schema/encoding·불변 artifact 식별/검증·필수/선택 field와 unknown/duplicate 처리.
2. byte/개수/depth·map 제한과 초과 동작. ADR-082 수치를 근거 없이 복제하지 않음.
3. 생략 policy default와 명시 policy의 profile 선택, 모호한 후보/unsupported/config 실패 분류.
4. component/composite canonical projection·vector·Compute exact payload 대응·배포 digest 검증 근거.
5. 실제 legacy 저장 형식 inventory·지원할 decoder 목록/selector·정상/미지원/손상 예제.
6. 조립 실패와 feature/runtime readiness 연결, current 교체/명시 차단 gate·수정 배포 절차.

helper 파일명·내부 함수 배치는 실제 소비 범위에서 구현 시 결정한다. public endpoint/enum/hash/profile이나 운영 값을 편의상 추가하지 않는다.
현재 필수 callback·Tx 밖 준비·원 key/fence/Insert+Complete·전체 writer/실제 UNKNOWN gate는 그대로 유지한다.

## 수용 계획

아래 IPR-A는 이 문서의 계획 ID다. 아직 실행하지 않았으며 Context TR-ACC/CIS를 대체하지 않는다.

| ID | 검증할 성질 |
|---|---|
| IPR-A01 | 정상 manifest를 한 snapshot으로 선택하고 default/명시 policy가 결정된 exact pin을 반환 |
| IPR-A02 | 파일 부재/잘못된 schema·중복/unknown·예산 초과·모호한 profile이면 실패, default 보정 없음 |
| IPR-A03 | field 변경 시 component/composite hash와 정본 vector 일치/불일치 판정, 서로 다른 codec 혼용 없음 |
| IPR-A04 | 실제 Compute exact projection/지원·배포 digest와 연결, synthetic hash/commit만으로 승인 불가 |
| IPR-A05 | current 변경/신규 지원 종료/provider 장애와 무관한 정상 legacy 원 receipt 복구 |
| IPR-A06 | 미지원 정상 과거 형식과 검증된 손상 구분, 입증된 decoder만 지원·원 JSON/identity/row 무변경 |
| IPR-A07 | 파일/registry 준비는 business Tx 밖, winner pin 보존·기존 Guard/원자성 회귀 |
| IPR-A08 | startup/재구성 snapshot 일관성·기존 명시 차단 gate, 실제 runtime readiness/운영 전환 |

이번 문서는 fixture vector·실제 manifest·DB inventory를 생성/실행한 증거가 아니다. [실제 수행 범위](../../engineering/IMPORT_PIN_PROVIDER_REVIEW.md)를 따른다.
