# Kotlin issuer 고정 fixture

Core `c91a466a1c485563b6b770a9d72c7b572caf0b9a`의 실제 Kotlin issuer가 생성한
18개 token/public key를 기존 `experiments/memberauthority/testdata/`에서 복사했다.
원 manifest와 token bytes는 보존했다. vector 파일의 Git LF 원문 hash를 검사하며
새 경로의 JSON checkout도 `.gitattributes`로 LF를 고정한다. private key는 없다.

원 `KOTLIN_ISSUER_SOURCE.json`의 verificationScope는 이전 실험의 기록이다.
새 테스트는 production package의 서비스 인증·JWT 검증·Core TLS contract fixture·
조회 조립을 검사한다. 실제 Core network/Member DB 실행이나 새 issuer 생산 실행은 아니다.
