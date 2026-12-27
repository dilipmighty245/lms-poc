package root

import (
	"lms-poc/datamodel/directory"
	"lms-poc/datamodel/platform"

	"github.com/dilipmighty245/graph-framework-for-microservices/nexus/nexus"
)

type Root struct {
	nexus.SingletonNode

	Platform  platform.Platform   `nexus:"child"`
	Directory directory.Directory `nexus:"child"`
}
