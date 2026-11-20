# ADR-085 hash vector와 출처/terms 계약 검토

기준일: 2026-11-20. Context `8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc`, Go 검토 전 `5dd2a242055b27de62872730045a0735c0740681`, integration 선행 map `0fde1b462aa3f709d49a39acf34301015799b143`를 기준으로 한다.
[정본 vector](https://github.com/refinvest-dev/context/blob/8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc/fixtures/trading-import-pins/README.md)·[채택 정책](../docs/design/import-pin-policy-adoption.md)·[원 출처/terms 논리 계약](../docs/design/import-pin-provenance-storage.md)을 연결했다.

## 실제 결과

Node 생성기로 6개 pin의 18 projection/canonical JSON/UTF-8 hex/SHA-256을 고정하고 Python의 별도 UTF-16 정렬·string 처리·hashlib로 저장값을 검증했다.
동등 표현 3개·component 독립성/전파 관계 3개·거절 입력 24개도 통과했다. 24개는 중복/형식/자기 hash/composite/잘못된 projection·Unicode와 mutable/공백/control 값 등을 포함한다.
기존 Context normalization identity·Analytics 정적 계약도 통과했다. 기존 RefResolver deprecation warning과 실제 실패를 구분했다.
integration 선행 분류는 14개 map·13개 publish 회귀가 로컬 통과했다. 새 경로가 없거나 일부만 있어도 허용하고, exact 파일 외 backup/nested 파일은 계속 거절한다.
Context fixture 전파가 자동 apply됐거나 E2E가 성공한 결과는 아니다. 생성기/검증기는 계약 전용이며 production Go hasher/Compute/등록 승인 테스트가 아니다.

두 component의 합성 build digest·instrument terms는 실제 배포 artifact가 아니다. 기존 c/d/e 반복 component hash vector와 input/result/flat hash는 보존했다.
정상 Unicode 보충/private-use key의 UTF-16 순서와 NFC/NFD 차이를 명시적으로 검증했다. 일반 JCS number 지원을 주장하지 않는다.

## 저장/공급 계약과 미구현

PreparedPinSelection/NativeOrigin·CreationReceipt/LegacyReadProof·PinnedTermsSnapshot의 논리 경계, 원 Session 종속 관계 후보·단일 Tx Insert/Complete·승자/UNKNOWN·부재/legacy 판별을 작성했다.
현재 Port/DTO/DB에는 이를 구현하지 않았다. 새 Aggregate/패키지·ORM base·runtime route/job·migration을 추가하지 않았다.
원 metadata의 durable 보관과 실제 terms/Compute 지원을 구분하며 DB FK만으로 Object 부재·삭제 경합을 보장한다고 하지 않는다.

## 남은 조건

실제 Go/Compute vector consumer·신뢰된 승인/terms artifact 계약·원 출처/legacy proof 물리 carrier/SQL/FK/경합·실제 DB inventory·HTTP/운영 수용은 남아 있다.
고정 vector의 외부 metadata LF/CRLF에서도 Node/Python 검증이 동일하게 통과했고 canonical string/bytes/hash는 변경하지 않았다.
선행 integration 분류와 consumer snapshot 반영 순서를 지켜야 한다. integration #62의 snapshot/smoke CI 실패 로그에서 기존 Web OpenAPI·Core 문서 미전파를 확인했다. Core #145·Web #48 반영 뒤 재확인해야 한다. Context preview는 새 분류가 main에 반영되기 전 보류하며 실패를 성공으로 표시하지 않는다.
문서 링크/anchor·고정 source·허용 변경 범위·환경/사용자 파일 20개 hash를 검사한다. 로컬 검사 helper/로그는 integration ignored 산출물이며 제품 정본으로 복제/커밋하지 않는다.

## 선행 전파 후속 확인

위 integration #62의 실패/보류는 당시 snapshot 상태의 기록이다. 후속 확인에서 Core #145·Web #48·integration #62의 병합과 로컬 main 반영을 확인했다.
Core merge `33b0b1f1089d1ec776d92ae24ef2fdc975002ac6`, Web merge `79b11966c37717f8683a124325f40a990cb28197`, integration merge `306f08eed5977e2a8b3ddeca06f9e36cc6611875`가 기준이다.
새 분류를 사용한 read-only 전파 plan은 통과했고 [Context vector PR](https://github.com/refinvest-dev/context/pull/85)을 생성했다. 현재 Context preview 보류 조건은 해소됐다.
이 확인은 vector consumer snapshot의 실제 apply·E2E/배포 수용을 뜻하지 않는다. 반영 순서는 Context vector → 이 Go 문서이며, 각 PR의 정확 head CI와 실제 후속 snapshot을 따로 확인한다.
