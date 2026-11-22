# Import pin 지원 후보·다음 격리 구현 범위

상태: **source/fixture 실행 관측, 승인 profile 없음(2026-11-21)**.
[공급 V1](import-pin-supply-contract.md)과 [release 신뢰 계약](import-pin-release-verification.md)을 유지한다.
실제 실행·DB 집계는 [검토 기록](../../engineering/import-pin-readiness/README.md), legacy 범위는 [inventory 절차](import-pin-legacy-inventory.md)를 따른다.

## 현재 후보가 뜻하는 것

Compute `34dd189b458e379522014b68ef0a051e771b00d8`의 실제 `SUPPORTED_VERSION_SET` 필드와 test helper의 synthetic terms 한 개를 조합해
신규 ADR-085 N/R hash를 계산하고 source bridge에 대조했다. 값은 [source-candidate.json](../../engineering/import-pin-readiness/source-candidate.json)에 보관한다.
이는 source 대응을 재현하는 감사 자료다. 새 Context golden vector·지원 catalog·manifest·approval evidence가 아니다.
두 역할의 semantic implementationDigest는 현재 bridge가 요구하는 동일 supported 값으로 고정했다. flat engine hash/기존 vector는 바꾸지 않았다.
이 source 후보는 Python reference checker로 계산/검증한 관측이다. 후속 [Go identity 격리 구현/공식 oracle 검증](../../engineering/IMPORT_PIN_IDENTITY_VERIFICATION.md)을 수행했다. 실제 runtime provider/승인 공급과는 구분한다.

| 검토 항목 | 실제 관측 | 승인/구현 전에 남은 것 |
|---|---|---|
| source version/semantic digest | 현 registry에 맞춘 nested 후보가 bridge를 통과 | 실제 배포 image/binary와의 결속. source commit·semantic digest를 build SHA로 대체하지 않음 |
| component/composite hash | reference checker는 변조한 세 hash를 각각 거절 | bridge는 세 변조를 모두 허용. 신규 승인 경계의 Go 검증과 실제 소비자 수용 필요 |
| exact version/map | adapter version·terms key 집합 불일치는 bridge가 거절 | approved full catalog/actual descriptor의 신뢰된 공급·불변 binding |
| actual terms | 기존 8-field DTO→descriptor의 decimal 원문 왕복 확인 | version은 같고 실제 priceTick이 달라도 bridge는 version map만 비교. 공급 계약의 exact descriptor 검증 필요 |
| product | 현재 identity의 declaredProduct는 USDT literal. USDC 거절 확인 | 공급 Schema의 자유 문자열을 현재 Compute 지원으로 확대하지 않음. 실제 후보의 asset/scope를 대조 |
| 계산 | synthetic 정상 engine episode/eligible 각 1개, 관련 기존 테스트 62개 통과 | 전체 승인 catalog·실제 HTTP/DB·process/장애·운영 수용은 별도 |

현재 [Compute identity/bridge](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/contracts/normalization/identity.py),
[semantic registry](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/trading_review/versions.py),
[fixture helper](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/tests/trading_review_support.py)를 근거로 한다.
공급 Schema를 USDT-only로 변경한 것은 아니다. 기술 shape의 허용 범위와 개별 release의 실제 실행 가능 범위를 구분한다.
[현재 Context wire](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/openapi/compute-api.yaml#L1190)도 declaredProduct의 settlementAsset을 USDT로 제한한다. 다른 asset을 현재 identity로 우회 전송하지 않으며, 범위를 넓히려면 정본 wire/version 계약부터 검토한다.
codec 왕복 전용 decimal 변형은 source-candidate의 decimalRoundtripFixture로 분리했다. 원 fixtureTerms/승인 실제 값으로 혼용하지 않는다.

이 관측을 이유로 Compute의 기존 V1/legacy 입력을 일괄 ADR-085 hash로 재검증하지 않는다.
input identity의 hashSpecificationVersion과 신규 승인 pin의 hash rule은 서로 다른 계약이다. 새 Go 승인 경계에 명시적으로 적용하고, 기존 wire/consumer·legacy는 그 profile과 원 규칙을 확인한 범위에서 유지한다.

## 실제 공급 근거의 준비 상태

| 필요 근거 | 현재 확인/미확인 |
|---|---|
| 전체 catalog와 actual terms의 불변 원 bytes | 테스트 한 instrument만 관측. 실제 catalog 목록/취득 시점/허용 범위·bytes는 미확인 |
| producer/reader/Compute 실행물 | 해당 release의 검증한 immutable build/image artifact 없음. Python interpreter checksum이나 source tree hash로 메우지 않음 |
| 지원 report | synthetic probe/test 결과는 있으나 실제 공급 조합의 승인 report·검토자/회수 경로는 미설치 |
| 외부 expected release SHA·보호된 공급 | 파일 계약은 고정됐으나 운영 공급/승인 권위·배포 혼재/차단 전파는 미검증 |
| legacy 읽기 profile | 원 producer/행별 binding/proof 미입증. fixture 집계를 허용 decoder 목록으로 승격하지 않음 |

위 부재는 조사 범위에서의 미확인이다. 저장소 밖 모든 배포물/DB가 없다고 단정하는 결과가 아니다.
실제 승인 공급물은 [release 검증 순서](import-pin-release-verification.md#검증-순서와-원자-공개)로 확인한다.
신규 접수 시 Compute 실시간 질의를 의무화하거나 정상 원 receipt에 현재 승인/과거 binary를 다시 요구하지 않는다.

## 구현을 나눌 순서

실제 운영 근거가 준비될 때까지 모든 기술 구현을 멈출 필요는 없다. 다음은 **격리 구현과 연결/운영 종료 조건**을 구분한 범위다.
각 단계에서 빈 Port/Facade·미사용 runtime package를 미리 생성하지 않는다. 위치는 실제 소비자와 기존 architecture 경계를 따른다.

| 순서 | 구현 범위 | 그 단계에서 요구하지 않는 것 / 연결 전 필요한 것 |
|---|---|---|
| 1. 신규 identity의 Go 격리 구현 | 신규 N/R-only shape·byte/depth/중복/Unicode·scoped JCS·세 hash와 Context 6 pin/18 triple/거절 oracle의 Go 대조 | 실제 승인 catalog/운영 secret 없이 검증 가능. 기존 legacy Decode/Create/HTTP와 분리하고 현 Session을 재검증/재작성하지 않음 |
| 2. Origin/archive PostgreSQL 격리 검증 | native 표시/양방향 FK·exact binding·원 bytes·동일 Tx rollback/승자·공유 자원·UNKNOWN 수용을 테스트 전용 schema에서 검증 | 실제 인계 DB에 DDL 적용하지 않음. nullable 표시를 legacy proof로 해석하지 않음 |
| 3. 실제 소비자 provider/Store 연결 | 검증한 snapshot·원 출처·archive 입력과 receipt의 작은 값/능력을 기존 접수 Tx에 연결 | 실제 공급 근거·지원 profile·원 receipt/형식별 decoder/예산을 연결 범위에 맞춰 검증. 모듈/신뢰 경계를 우회하지 않음 |
| 4. 기존 DB/HTTP·운영 인계 | 확정 target의 설치/upgrade·legacy proof·권위/consumer/전체 writer·backup/차단·배포 실행물 수용 | target/history·최소 권한·Core TR writer 중단/복구 증거 전 실제 서비스 활성화 금지 |

1번은 [experiments/importpinidentity](../../experiments/importpinidentity/README.md)에서 공식 oracle을 소비하는 Go 격리 구현으로 수행했다. runtime/provider·legacy는 연결하지 않았다.
2번도 [Origin/archive SQL 실험](../../engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)에서 FK·bytes·원자성/replay·GC 경합의 일부를 검증했다. 전체 IPS-A 완료는 아니다.
A06도 후속 [실제 UNKNOWN 복구 실험](../../engineering/IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)에서 retained native fixture의 응답 유실/in-flight·원 fence 복구를 검증했다. 실제 namespace 수명/삭제·운영 수용까지 완료한 것은 아니다.
[소비자 계약](import-pin-consumer-contract.md)의 값/순수 Native binding은 [31번](../architecture/31-import-pin-values.md)에서 격리 구현했다. 후속 [32번](../architecture/32-import-native-admission.md)에서 Native Create/Store/receipt를 격리 연결했다. 후속 [33번 provider](../architecture/33-import-pin-provider.md)에서 전체 Schema/trust·불변 snapshot과 root 준비 진입점을 격리 구현했다.
[검증 기록](../../engineering/IMPORT_PIN_PROVIDER_VERIFICATION.md)의 synthetic verifier/in-process Create 연결과 실제 승인 공급은 구분한다. [설치/승인 정책](import-pin-installation-policy.md)·[ADR-0005](../adr/0005-protected-import-pin-installation.md)로 공급/승인 record·build/실패 정책과 IPI-A01~06을 확정했다. [local installer·strict 승인 record decoder/exact verifier](../architecture/34-import-pin-installer.md)를 격리 구현했다. [IPI별 검증/잔여 범위](../../engineering/IMPORT_PIN_INSTALLER_VERIFICATION.md)를 따른다. [runtime 연결 설계/IRT gate](import-pin-runtime-integration.md)에서 실제 build/report·보호된 승인 근거와 role별 연결 조건을 정리했다. 기존 T04의 ID 초기화/정상 발급 분리 계약을 먼저 구체화하고 config/bootstrap 격리 구현·실제 HTTP/운영 수용을 나눈다. 실제 release/build/report 공급 근거·runtime/운영 승인은 별도다. 현재 연결의 실제 IPC 범위는 [검증 기록](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)을 따른다. 제품 hash/공급 Schema 재논의·실제 승인 공급물 준비 완료로 해석하지 않는다.
1/2번 fixture 실험을 3/4번 business 연결·실제 전체 SQL/운영 완료로 표시하지 않는다.
실제 legacy가 없는 신규 설치로 확인되면 역사 행별 proof 설치는 불필요할 수 있으나, schema authority·ID/backup·정상 replay 불변식은 유지한다.
