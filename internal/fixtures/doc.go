// Package fixtures — интеграционные тесты общих taskfiles на фикстурах tests/ (тег integration;
// нужны Docker и сеть; task test-fixtures), тесты пресетов Renovate (тег renovate; нужны
// Node.js 24.10+ и сеть; task test-renovate) и проверка опубликованного выпуска platform-ci
// (тег release; нужны сеть и Go ровно DIST_GO_VERSION; task release-assets).
package fixtures
